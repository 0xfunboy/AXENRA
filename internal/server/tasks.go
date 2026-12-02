package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"axenra.local/app/internal/browser"
	"axenra.local/app/internal/taskboard"
)

type taskAction struct {
	ID        string         `json:"id"`
	Revision  uint64         `json:"revision"`
	RequestID string         `json:"requestId"`
	Action    string         `json:"action"`
	Tool      string         `json:"tool,omitempty"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

func (s *Server) initTasks() error {
	m, e := taskboard.New(s.Store)
	if e == nil {
		s.Tasks = m
	}
	return e
}
func (s *Server) taskRequest(r *http.Request) (any, error) {
	switch r.URL.Path {
	case "/v1/tasks":
		if r.Method == "GET" {
			if id := r.URL.Query().Get("id"); id != "" {
				return s.Tasks.Get(id)
			}
			if r.URL.Query().Get("archived") == "1" {
				return s.Tasks.Archived(r.URL.Query().Get("session"), r.URL.Query().Get("after"), 200)
			}
			return s.Tasks.List(r.URL.Query().Get("session")), nil
		}
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		var d taskboard.Definition
		if e := decode(r, &d); e != nil {
			return nil, e
		}
		return s.createTask(d)
	case "/v1/tasks/archive":
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		var p struct {
			ID       string `json:"id"`
			Revision uint64 `json:"revision"`
		}
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		return s.Tasks.Archive(p.ID, p.Revision)
	case "/v1/tasks/action":
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		var p taskAction
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		return s.actTask(r.Context(), "human", p)
	case "/v1/tasks/control":
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		var p struct {
			ID       string `json:"id"`
			Revision uint64 `json:"revision"`
			Owner    string `json:"owner"`
		}
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		t, e := s.Tasks.Get(p.ID)
		if e != nil {
			return nil, e
		}
		if t.Revision != p.Revision || t.State == "closed" {
			return nil, taskboard.ErrConflict
		}
		if p.Owner != "human" && p.Owner != "agent" {
			return nil, errors.New("human or agent owner required")
		}
		if p.Owner == "human" {
			_ = s.Approvals.Stop(t.Session)
		}
		c, e := s.Engine.Control(t.BrowserSession, p.Owner)
		if e != nil {
			return nil, e
		}
		t, e = s.Tasks.Invalidate(t.ID, "explicit task control transition")
		return map[string]any{"task": t, "control": c}, e
	case "/v1/tasks/view":
		if e := method(r, "GET"); e != nil {
			return nil, e
		}
		t, e := s.Tasks.Get(r.URL.Query().Get("id"))
		if e != nil {
			return nil, e
		}
		if t.State == "closed" || t.Tab == "" {
			return nil, errors.New("task has no open browser")
		}
		return s.Engine.Observe(r.Context(), t.BrowserSession, "screenshot", map[string]any{"tab": t.Tab})
	case "/v1/tasks/tabs":
		if e := method(r, "GET"); e != nil {
			return nil, e
		}
		t, e := s.Tasks.Get(r.URL.Query().Get("id"))
		if e != nil {
			return nil, e
		}
		if t.State == "closed" || t.Tab == "" {
			return []browser.Target{}, nil
		}
		return s.Engine.Observe(r.Context(), t.BrowserSession, "tabs", nil)
	}
	return nil, errors.New("unknown task route")
}
func (s *Server) createTask(d taskboard.Definition) (any, error) {
	if _, ok := s.Config.Session(d.Session); !ok {
		return nil, errors.New("register the parent workspace first")
	}
	if _, exists := s.Config.Session("task-" + d.ID); exists {
		return nil, errors.New("task namespace collides with a registered legacy workspace")
	}
	t, replay, e := s.Tasks.Create(d)
	if e == nil && !replay {
		_, _ = s.Store.Append(d.Session, "task.created", map[string]any{"id": t.ID, "title": t.Title})
	}
	return map[string]any{"task": t, "replayed": replay}, e
}
func (s *Server) actTask(ctx context.Context, actor string, p taskAction) (any, error) {
	t, e := s.Tasks.Get(p.ID)
	if e != nil {
		return nil, e
	}
	if _, ok := s.Config.Session(t.Session); !ok {
		return nil, errors.New("task parent workspace is no longer registered")
	}
	if p.Action == "call" {
		p.Tool = browser.Canonical(p.Tool)
		if !primitive(p.Tool) || p.Tool == "open-browser" || p.Tool == "close-browser" || p.Tool == "upload" {
			return nil, errors.New("task accepts owned browser primitives only; lifecycle and uploads are separate authorities")
		}
		if e = validateArgs(p.Tool, p.Arguments); e != nil {
			return nil, e
		}
	}
	// Agent callers cannot acquire control by creating an ID. Parent control and
	// normal MCP approvals still apply; opening transfers only that explicit grant.
	if actor == "agent" {
		c, ce := s.Engine.Control(t.Session, "")
		if ce != nil || c.Owner != "agent" {
			return nil, errors.New("parent workspace is under human control")
		}
		if p.Action != "open" {
			tc, _ := s.Engine.Control(t.BrowserSession, "")
			if tc.Owner != "agent" {
				return nil, errors.New("task is under human control")
			}
		}
	} else if p.Action == "call" {
		c, _ := s.Engine.Control(t.BrowserSession, "")
		if c.Owner != "human" {
			return nil, errors.New("take task control before a manual action")
		}
	}
	lease, replay, e := s.Tasks.Begin(p.ID, p.Revision, p.RequestID, p.Action, map[string]any{"tool": p.Tool, "arguments": p.Arguments})
	if e != nil {
		return nil, e
	}
	if replay {
		r, _ := s.Tasks.Receipt(lease.Task, p.RequestID)
		return map[string]any{"task": lease.Task, "receipt": r, "replayed": true, "executed": false}, nil
	}
	t = lease.Task
	_, _ = s.Store.Append(t.Session, "task.operation.started", map[string]any{"taskId": t.ID, "requestId": p.RequestID, "action": p.Action, "tool": p.Tool})
	ctx, cancel := context.WithTimeout(ctx, 80*time.Second)
	defer cancel()
	out := taskboard.Outcome{}
	var result any
	switch p.Action {
	case "open":
		_, out.Err = s.Engine.Control(t.BrowserSession, actor)
		if out.Err == nil {
			result, out.Err = s.Engine.Run(ctx, t.BrowserSession, actor, "open-browser", map[string]any{"url": t.URL})
			if tab, ok := result.(browser.Target); ok {
				out.Tab = tab.ID
			}
		}
	case "call":
		args := map[string]any{}
		for k, v := range p.Arguments {
			args[k] = v
		}
		if _, ok := args["tab"]; !ok && t.Tab != "" {
			args["tab"] = t.Tab
		}
		result, out.Err = s.Engine.Run(ctx, t.BrowserSession, actor, p.Tool, args)
		if ctrl, ce := s.Engine.Control(t.BrowserSession, ""); ce == nil {
			out.Tab = ctrl.Tab
		}
	case "verify":
		before, _ := s.Engine.Control(t.BrowserSession, "")
		for _, check := range t.Checks {
			ev := taskboard.Evidence{Check: check, At: time.Now().UTC(), Generation: t.Generation}
			var err error
			if check.Kind == "artifact" {
				var a browser.Artifact
				a, err = browser.VerifyArtifact(s.Store.Root, t.BrowserSession, check.ArtifactID)
				if err == nil {
					ev.Detail = fmt.Sprintf("%d bytes; SHA-256 %s", a.Size, a.SHA256)
				}
			} else {
				name := "assert-" + check.Kind
				args := map[string]any{"tab": t.Tab}
				switch check.Kind {
				case "url", "title":
					args["expected"] = check.Expected
				case "text":
					args["target"] = check.Target
					args["text"] = check.Expected
					args["match"] = "exact"
				case "visible", "image-ready":
					args["target"] = check.Target
				}
				_, err = s.Engine.Observe(ctx, t.BrowserSession, name, args)
				if err == nil {
					ev.Detail = "Configured assertion passed on the owned task tab."
				}
			}
			ev.Passed = err == nil
			if err != nil {
				ev.Detail = err.Error()
			}
			out.Evidence = append(out.Evidence, ev)
		}
		after, _ := s.Engine.Control(t.BrowserSession, "")
		if after.Epoch != before.Epoch {
			out.Err = errors.New("control changed during verification; observations invalidated")
		}
		result = out.Evidence
	case "close":
		_, _ = s.Engine.Control(t.BrowserSession, "human")
		out.Err = s.Engine.RetireTask(t.BrowserSession)
	}
	finished, finishErr := s.Tasks.Finish(lease, out)
	if finishErr != nil {
		return nil, finishErr
	}
	r, _ := s.Tasks.Receipt(finished, p.RequestID)
	_, _ = s.Store.Append(t.Session, "task.operation.finished", map[string]any{"taskId": t.ID, "requestId": p.RequestID, "state": finished.State, "receipt": r.State})
	return map[string]any{"task": finished, "receipt": r, "result": result, "replayed": false, "executed": true, "note": "Verified means these explicit checks passed at the recorded time, not that arbitrary business goals succeeded."}, nil
}
func (s *Server) taskTool(ctx context.Context, sid, actor, name string, a map[string]any) (any, error) {
	if name == "task-status" {
		if id := arg(a, "id"); id != "" {
			t, e := s.Tasks.Get(id)
			if e != nil {
				return nil, e
			}
			if t.Session != sid {
				return nil, errForbidden
			}
			return t, nil
		}
		return s.Tasks.List(sid), nil
	}
	if arg(a, "action") == "create" {
		raw, e := json.Marshal(object(a, "definition"))
		if e != nil {
			return nil, e
		}
		var d taskboard.Definition
		if e = json.Unmarshal(raw, &d); e != nil {
			return nil, e
		}
		if d.Session != "" && d.Session != sid {
			return nil, errForbidden
		}
		d.Session = sid
		return s.createTask(d)
	}
	p := taskAction{ID: arg(a, "id"), Revision: uint64(num(a, "revision", 0)), RequestID: arg(a, "requestId"), Action: arg(a, "action"), Tool: arg(a, "tool"), Arguments: object(a, "arguments")}
	t, e := s.Tasks.Get(p.ID)
	if e != nil {
		return nil, e
	}
	if t.Session != sid {
		return nil, errForbidden
	}
	return s.actTask(ctx, actor, p)
}
