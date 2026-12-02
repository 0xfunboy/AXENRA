package server

import (
	"axenra.local/app/internal/browser"
	"axenra.local/app/internal/control"
	"axenra.local/app/internal/taskboard"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func taskFixture() taskboard.Definition {
	return taskboard.Definition{ID: "test-task", Session: "one", Title: "Local fixture", URL: "about:blank", Checks: []taskboard.Check{{Kind: "title", Expected: "Fixture"}}}
}
func TestNewControlSurfacesAreAdminOnly(t *testing.T) {
	s, h, _ := setup(t)
	_, scope, _ := request(t, s, h, "POST", "/v1/tokens", s.Token, map[string]any{"session": "one", "label": "fixture"}, nil)
	b := bindTest(t, s)
	_, trigger, e := s.Grants.Mint(control.Grant{Label: "trigger", Chats: []string{b.ID}, Actions: []string{"read"}, Expires: time.Now().Add(time.Hour)})
	if e != nil {
		t.Fatal(e)
	}
	for _, token := range []string{scope["token"].(string), trigger, ""} {
		for _, p := range []string{"/v1/tasks", "/v1/tasks/action", "/v1/machines", "/v1/machines/desktops", "/v1/machines/ticket", "/v1/machines/stream", "/v1/browser/frame", "/v1/browser/frame-input", "/v1/mcp-surface"} {
			t.Run(p+"/"+token[:min(len(token), 3)], func(t *testing.T) {
				code, _, _ := request(t, s, h, "GET", p, token, nil, nil)
				if code != 403 && code != 401 {
					t.Fatal(code, p)
				}
			})
		}
	}
}
func TestTasksPersistBeforeBrowserAndScopeActions(t *testing.T) {
	s, h, _ := setup(t)
	code, out, _ := request(t, s, h, "POST", "/v1/tasks", s.Token, taskFixture(), nil)
	if code != 200 || out["replayed"] != false {
		t.Fatal(code, out)
	}
	if len(s.Engine.SessionIDs()) != 0 {
		t.Fatal("creating task started browser")
	}
	code, _, _ = request(t, s, h, "POST", "/v1/tasks", s.Token, taskFixture(), nil)
	if code != 200 {
		t.Fatal(code)
	}
	if _, e := s.taskTool(context.Background(), "two", "agent", "task-status", map[string]any{"id": "test-task"}); e == nil {
		t.Fatal("cross workspace leak")
	}
	if _, e := s.taskTool(context.Background(), "two", "agent", "task-action", map[string]any{"id": "test-task", "action": "open", "revision": 1, "requestId": "cross"}); e == nil {
		t.Fatal("cross workspace action")
	}
	for _, p := range []string{"/v1/sessions?session=one", "/v1/tasks/action"} {
		body := any(nil)
		method := "DELETE"
		if p == "/v1/tasks/action" {
			method = "POST"
			body = taskAction{ID: "test-task", Revision: 99, RequestID: "stale", Action: "open"}
		}
		code, _, _ = request(t, s, h, method, p, s.Token, body, nil)
		if code < 400 {
			t.Fatal(p, code)
		}
	}
}
func TestTaskLifecycleRetainsArtifactsAndArchives(t *testing.T) {
	s, h, _ := setup(t)
	v, _, e := s.Tasks.Create(taskFixture())
	if e != nil {
		t.Fatal(e)
	}
	code, out, _ := request(t, s, h, "POST", "/v1/tasks/action", s.Token, taskAction{ID: v.ID, Revision: v.Revision, RequestID: "open", Action: "open"}, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	v, _ = s.Tasks.Get(v.ID)
	if v.State != "active" || v.Tab != "fixture" {
		t.Fatal(v)
	}
	a, e := browser.SaveArtifact(s.Store.Root, v.BrowserSession, "proof.txt", []byte("proof"))
	if e != nil {
		t.Fatal(e)
	}
	code, out, _ = request(t, s, h, "POST", "/v1/tasks/action", s.Token, taskAction{ID: v.ID, Revision: v.Revision, RequestID: "close", Action: "close"}, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	if _, e = browser.VerifyArtifact(s.Store.Root, v.BrowserSession, a.ID); e != nil {
		t.Fatal("close deleted evidence", e)
	}
	v, _ = s.Tasks.Get(v.ID)
	code, out, _ = request(t, s, h, "POST", "/v1/tasks/archive", s.Token, map[string]any{"id": v.ID, "revision": v.Revision}, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	code, out, _ = request(t, s, h, "POST", "/v1/tasks", s.Token, taskFixture(), nil)
	if code != 200 || out["replayed"] != true {
		t.Fatal("archive recreated", code, out)
	}
}
func TestParentTakeoverCancelsTaskLease(t *testing.T) {
	s, h, _ := setup(t)
	v, _, _ := s.Tasks.Create(taskFixture())
	l, _, _ := s.Tasks.Begin(v.ID, v.Revision, "open", "open", nil)
	v, _ = s.Tasks.Finish(l, taskboard.Outcome{Tab: "fixture"})
	s.Engine.Control("one", "agent")
	s.Engine.Control(v.BrowserSession, "agent")
	l, _, _ = s.Tasks.Begin(v.ID, v.Revision, "call", "call", nil)
	code, out, _ := request(t, s, h, "POST", "/v1/control", s.Token, map[string]any{"session": "one", "owner": "human"}, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	c, _ := s.Engine.Control(v.BrowserSession, "")
	if c.Owner != "human" {
		t.Fatal("child authority survived parent takeover")
	}
	if _, e := s.Tasks.Finish(l, taskboard.Outcome{}); e == nil {
		t.Fatal("late completion accepted")
	}
}
func TestCompactMCPDiscoveryMatchesDispatch(t *testing.T) {
	s, h, _ := setup(t)
	b := backend{s: s, session: "one", allowed: []string{"one", "two"}}
	s.Engine.Control("one", "agent")
	s.Engine.Control("two", "agent")
	full, e := b.ListTools(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	code, out, _ := request(t, s, h, "PUT", "/v1/mcp-surface", s.Token, map[string]any{"mode": "compact"}, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	compact, e := b.ListTools(context.Background())
	if e != nil || len(compact) >= len(full) {
		t.Fatal(len(compact), len(full), e)
	}
	names := map[string]bool{}
	for _, v := range compact {
		names[v.Name] = true
	}
	if names["click"] || !names["browser-operation"] || !names["task-action"] {
		t.Fatal(names)
	}
	for _, name := range []string{"click", "fill", "navigate"} {
		if _, e = b.CallTool(context.Background(), name, map[string]any{}); e == nil || !strings.Contains(e.Error(), "not published") {
			t.Fatal(name, e)
		}
	}
	if _, e = b.CallTool(context.Background(), "workspace-call", map[string]any{"session": "two", "tool": "click", "arguments": map[string]any{}}); e == nil || !strings.Contains(e.Error(), "not published") {
		t.Fatal(e)
	}
	if _, e = b.CallTool(context.Background(), "browser-schema", map[string]any{}); e != nil {
		t.Fatal(e)
	}
}
func TestLegacyIdentityPinsAreEnforced(t *testing.T) {
	s, h, _ := setup(t)
	for _, headers := range []map[string]string{{"X-Svolo-Expected-Instance": "wrong"}, {"X-AXENRA-Expected-Instance": s.InstanceID, "X-Svolo-Expected-Instance": "wrong"}, {"X-Svolo-Expected-Workspace": "wrong", "X-Svolo-Workspace-Session": "one"}} {
		code, _, _ := request(t, s, h, "POST", "/v1/sessions", s.Token, Session{ID: "must-not-create", Workspace: t.TempDir()}, headers)
		if code != 409 {
			t.Fatal(code, headers)
		}
	}
	code, _, hdr := request(t, s, h, "GET", "/v1/health", s.Token, nil, map[string]string{"X-Svolo-Expected-Instance": s.InstanceID})
	if code != 200 || hdr.Get("X-Svolo-Instance") != s.InstanceID {
		t.Fatal(code, hdr)
	}
}
func TestMachineBindingAndInventoryRemainPassive(t *testing.T) {
	s, h, _ := setup(t)
	for _, body := range []map[string]any{{"session": "one", "address": "0.0.0.0:5900", "dedicated": true}, {"session": "one", "address": "127.0.0.1:5900", "dedicated": false}, {"session": "unknown", "address": "127.0.0.1:5900", "dedicated": true}} {
		code, _, _ := request(t, s, h, "PUT", "/v1/machines/desktops", s.Token, body, nil)
		if code < 400 {
			t.Fatal("unsafe binding", code)
		}
	}
	code, out, _ := request(t, s, h, "GET", "/v1/machines", s.Token, nil, nil)
	if code != 200 || len(s.Engine.SessionIDs()) != 0 {
		t.Fatal(code, out)
	}
	if _, ok := out["machines"]; !ok {
		t.Fatal(out)
	}
	code, out, _ = request(t, s, h, "PUT", "/v1/machines/desktops", s.Token, map[string]any{"session": "one", "address": "127.0.0.1:59999", "dedicated": true}, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	code, _, _ = request(t, s, h, "POST", "/v1/machines/ticket", s.Token, map[string]any{"session": "one", "interactive": true}, nil)
	if code < 400 {
		t.Fatal("input granted without ack")
	}
	code, out, _ = request(t, s, h, "POST", "/v1/machines/ticket", s.Token, map[string]any{"session": "one"}, nil)
	if code != 200 || out["interactive"] != false {
		t.Fatal(code, out)
	}
	serialized, _ := json.Marshal(out)
	if strings.Contains(string(serialized), s.Token) {
		t.Fatal("token leak")
	}
	code, _, _ = request(t, s, h, "POST", "/v1/sessions", s.Token, Session{ID: "one", Workspace: t.TempDir()}, nil)
	if code < 400 {
		t.Fatal("desktop retargeted")
	}
	cfg := s.Config.Get()
	cfg.Sessions = nil
	code, _, _ = request(t, s, h, "PUT", "/v1/config", s.Token, cfg, nil)
	if code < 400 {
		t.Fatal("desktop binding orphaned")
	}
}
