package server

import (
	"axenra.local/app/internal/atp"
	"axenra.local/app/internal/chat"
	"axenra.local/app/internal/control"
	"axenra.local/app/internal/jobs"
	"axenra.local/app/internal/ssh"
	"axenra.local/app/internal/store"
	"axenra.local/app/internal/tunnel"
	"axenra.local/app/internal/workspace"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (s *Server) initUnified(opts Options) error {
	var id string
	if e := s.Store.Read("instance-id", &id); e != nil {
		if !os.IsNotExist(e) {
			return e
		}
		id = store.ID()
		if e = s.Store.Write("instance-id", id); e != nil {
			return e
		}
	}
	s.InstanceID = id
	tm, e := tunnel.New(s.Store)
	if e != nil {
		return e
	}
	s.Tunnel = tm
	grants, e := control.New(s.Store)
	if e != nil {
		return e
	}
	s.Grants = grants
	j, e := jobs.New(s.Store)
	if e != nil {
		return e
	}
	s.Jobs = j
	driver := opts.ChatDriver
	if driver == nil {
		browserDriver := chat.NewBrowser(newChatTransport(opts, s.Store.Root))
		driver = chat.NewRouterDriver(browserDriver, chat.NewGemrouterDriver())
	}
	c, e := chat.New(s.Store, driver)
	if e != nil {
		return e
	}
	s.Chat = c
	c.ResolveAttachments = s.resolveAttachments
	s.ATP.Load = func(o atp.RunOptions) (atp.Plan, error) {
		bound, e := s.Chat.Get(o.ChatID)
		if e != nil || !bound.AllowsSession(o.Session) {
			return atp.Plan{}, errors.New("plan target not authorized")
		}
		ss, ok := s.Config.Session(o.Session)
		if !ok {
			return atp.Plan{}, errors.New("workspace missing")
		}
		if ss.HostID != "" {
			if e = s.verifyRemote(s.ctx, ss); e != nil {
				return atp.Plan{}, e
			}
			v, e := s.remoteJSONBound(s.ctx, ss, "POST", "/v1/projects/atp", map[string]any{"session": ss.RemoteSession, "action": "read", "plan": o.Plan})
			if e != nil {
				return atp.Plan{}, e
			}
			raw, e := json.Marshal(v)
			if e != nil {
				return atp.Plan{}, e
			}
			var p atp.Plan
			e = json.Unmarshal(raw, &p)
			return p, e
		}
		f, e := atp.Read(ss.Workspace, o.Plan)
		if e != nil {
			return atp.Plan{}, e
		}
		if f.Plan == nil {
			return atp.Plan{}, errors.New(f.Error)
		}
		return *f.Plan, nil
	}
	s.ATP.Outcome = func(id string) (string, error) { r, e := s.Chat.Request(id); return r.State, e }
	s.ATP.Submit = func(ctx context.Context, id, request, text string) (string, error) {
		b, e := s.Chat.Get(id)
		if e != nil {
			return "", e
		}
		r, _, e := s.Chat.Submit(chat.Input{ID: request, ChatID: id, Revision: b.Revision, Text: text})
		return r.ID, e
	}
	return nil
}
func allowed(c credential, chatID, action string) bool {
	return c.Admin || (c.Trigger != nil && c.Trigger.Allows(chatID, action))
}
func (s *Server) unified(w http.ResponseWriter, r *http.Request, c credential) {
	v, e := s.unifiedRequest(r, c)
	if e != nil {
		code := 400
		if errors.Is(e, chat.ErrNotFound) {
			code = 404
		}
		if errors.Is(e, chat.ErrConflict) || errors.Is(e, workspace.ErrRevision) {
			code = 409
		}
		if errors.Is(e, errForbidden) {
			code = 403
		}
		failHTTP(w, code, e)
		return
	}
	if v == nil {
		v = map[string]bool{"ok": true}
	}
	code := 200
	if r.URL.Path == "/v1/inputs" && r.Method == "POST" {
		code = 202
	}
	jsonOut(w, code, v)
}

var errForbidden = errors.New("credential does not authorize this operation")

func (s *Server) unifiedRequest(r *http.Request, c credential) (any, error) {
	q := r.URL.Query()
	switch r.URL.Path {
	case "/v1/readiness", "/v1/ensure":
		id := q.Get("chatId")
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		if !allowed(c, id, "ensure") {
			return nil, errForbidden
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		// Validate this exact binding before any global auto-start recovery.
		if _, e := s.Chat.Get(id); e != nil {
			return nil, e
		}
		var tunnelErr error
		if r.URL.Path == "/v1/ensure" {
			tunnelErr = s.Tunnel.EnsureAuto()
		}
		readiness, e := s.Chat.Ensure(ctx, id)
		readiness.Transport = s.Tunnel.Readiness()
		if tunnelErr != nil {
			readiness.Transport["recovery"] = "failed: review tunnel in the local UI"
		}
		return readiness, e
	case "/v1/chats":
		switch r.Method {
		case "GET":
			out := []chat.Binding{}
			for _, b := range s.Chat.List() {
				if allowed(c, b.ID, "read") {
					out = append(out, b)
				}
			}
			return out, nil
		case "POST", "PUT":
			if !c.Admin {
				return nil, errForbidden
			}
			var p struct {
				Binding          chat.Binding `json:"binding"`
				ExpectedRevision uint64       `json:"expectedRevision"`
			}
			if e := decode(r, &p); e != nil {
				return nil, e
			}
			for _, id := range p.Binding.AdditionalSessions {
				if _, ok := s.Config.Session(id); !ok {
					return nil, errors.New("additional workspace is not registered")
				}
			}
			sess, ok := s.Config.Session(p.Binding.Session)
			if !ok {
				return nil, errors.New("register workspace session before binding a chat")
			}
			if sess.HostID != "" {
				p.Binding.HostID = sess.HostID
				p.Binding.RemoteSession = sess.RemoteSession
				p.Binding.InstanceID = sess.InstanceID
			}
			return s.Chat.Put(p.Binding, p.ExpectedRevision)
		case "DELETE":
			if !c.Admin {
				return nil, errForbidden
			}
			var p struct {
				ID       string `json:"id"`
				Revision uint64 `json:"revision"`
			}
			if e := decode(r, &p); e != nil {
				return nil, e
			}
			return nil, s.Chat.Delete(p.ID, p.Revision)
		}
	case "/v1/inputs":
		if r.Method == "POST" {
			var p chat.Input
			if e := decode(r, &p); e != nil {
				return nil, e
			}
			if !allowed(c, p.ChatID, "send") {
				return nil, errForbidden
			}
			record, replay, e := s.Chat.Submit(p)
			return map[string]any{"request": record, "replayed": replay, "meaning": "admitted, not proof of delivery or completion"}, e
		}
		if r.Method == "GET" {
			if id := q.Get("id"); id != "" {
				v, e := s.Chat.Request(id)
				if e != nil {
					return nil, e
				}
				if !allowed(c, v.ChatID, "read") {
					return nil, errForbidden
				}
				return v, nil
			}
			id := q.Get("chatId")
			if !c.Admin && !allowed(c, id, "read") {
				return nil, errForbidden
			}
			return s.Chat.Requests(id), nil
		}
	case "/v1/chats/stop":
		var p struct {
			ID     string `json:"id"`
			TurnID string `json:"turnId"`
		}
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		v, e := s.Chat.Request(p.ID)
		if e != nil {
			return nil, e
		}
		if !allowed(c, v.ChatID, "stop") {
			return nil, errForbidden
		}
		return nil, s.Chat.Stop(r.Context(), p.ID, p.TurnID)
	}
	if !c.Admin {
		return nil, errForbidden
	}
	switch r.URL.Path {
	case "/v1/chats/control":
		var p struct {
			ChatID string `json:"chatId"`
			Paused bool   `json:"paused"`
		}
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		b, e := s.Chat.Pause(p.ChatID, p.Paused)
		if e == nil {
			owner := "agent"
			if p.Paused {
				owner = "human"
				for _, sid := range b.Sessions() {
					_ = s.Approvals.Stop(sid)
				}
			}
			for _, sid := range b.Sessions() {
				if _, e = s.Engine.Control(sid, owner); e != nil {
					break
				}
			}
		}
		return b, e
	case "/v1/chats/focus":
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		return nil, s.Chat.Focus(r.Context(), q.Get("chatId"))
	case "/v1/chats/view":
		if e := method(r, "GET"); e != nil {
			return nil, e
		}
		return s.Chat.Screenshot(r.Context(), q.Get("chatId"))
	case "/v1/chats/input":
		var p struct {
			ChatID    string         `json:"chatId"`
			Arguments map[string]any `json:"arguments"`
		}
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		b, e := s.Chat.Get(p.ChatID)
		if e != nil {
			return nil, e
		}
		for _, sid := range b.Sessions() {
			_, _ = s.Engine.Control(sid, "human")
		}
		for _, sid := range b.Sessions() {
			_ = s.Approvals.Stop(sid)
		}
		return nil, s.Chat.HumanInput(r.Context(), p.ChatID, p.Arguments)
	case "/v1/inputs/reconcile":
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		return s.Chat.Reconcile(r.Context(), q.Get("id"))
	case "/v1/grants":
		if r.Method == "GET" {
			return s.Grants.List(), nil
		}
		if r.Method == "DELETE" {
			return nil, s.Grants.Revoke(q.Get("id"))
		}
		if r.Method == "POST" {
			var g control.Grant
			if e := decode(r, &g); e != nil {
				return nil, e
			}
			for _, id := range g.Chats {
				if _, e := s.Chat.Get(id); e != nil {
					return nil, e
				}
			}
			out, token, e := s.Grants.Mint(g)
			return map[string]any{"grant": out, "token": token, "displayOnce": true}, e
		}
	case "/v1/ssh/import":
		var p struct {
			Path      string   `json:"path"`
			SSHBinary string   `json:"sshBinary"`
			Digest    string   `json:"digest"`
			Aliases   []string `json:"aliases"`
			Apply     bool     `json:"apply"`
		}
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		preview, e := ssh.Preview(p.Path)
		if e != nil {
			return nil, e
		}
		if !p.Apply {
			return preview, nil
		}
		if p.Digest != preview.Digest {
			return nil, errors.New("SSH configuration changed since preview; review again")
		}
		cfg := s.Config.Get()
		for _, a := range p.Aliases {
			found := false
			for _, v := range preview.Aliases {
				if a == v {
					found = true
				}
			}
			if !found {
				return nil, errors.New("alias not in reviewed configuration")
			}
			exists := false
			for j, h := range cfg.Hosts {
				if h.Alias == a && h.ConfigFile == preview.ConfigFile {
					cfg.Hosts[j].ConfigDigest = preview.Digest
					cfg.Hosts[j].SSHBinary = p.SSHBinary
					exists = true
				}
			}
			if !exists {
				cfg.Hosts = append(cfg.Hosts, ssh.Host{ID: store.ID(), Alias: a, Name: a, ConfigFile: preview.ConfigFile, ConfigDigest: preview.Digest, SSHBinary: p.SSHBinary, RemotePort: 7331, TokenRef: "ssh-pending-" + store.ID()})
			}
		}
		if e = s.Config.Set(cfg); e != nil {
			return nil, e
		}
		return cfg.Hosts, nil
	case "/v1/ssh/resolve":
		var p struct {
			Host   ssh.Host `json:"host"`
			Digest string   `json:"digest"`
		}
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		return s.SSH.ResolveHost(r.Context(), p.Host, p.Digest)
	case "/v1/ssh/health":
		if e := method(r, "GET"); e != nil {
			return nil, e
		}
		return s.remoteJSON(r.Context(), q.Get("hostId"), "GET", "/v1/health", nil)
	case "/v1/inputs/dismiss":
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		var p struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		}
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		return s.Chat.Dismiss(r.Context(), p.ID, p.Reason)
	case "/v1/ssh/sessions":
		if e := method(r, "GET"); e != nil {
			return nil, e
		}
		return s.remoteJSON(r.Context(), q.Get("hostId"), "GET", "/v1/sessions", nil)
	case "/v1/ssh/register-session":
		var p struct {
			HostID  string  `json:"hostId"`
			Session Session `json:"session"`
		}
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		if p.Session.HostID != "" {
			return nil, errors.New("nested remote workspace denied")
		}
		return s.remoteJSON(r.Context(), p.HostID, "POST", "/v1/sessions", p.Session)
	case "/v1/files":
		return s.filesRequest(r)
	case "/v1/jobs":
		return s.jobsRequest(r)
	case "/v1/attachments":
		return s.attachmentsRequest(r)
	case "/v1/connectors":
		return s.connectorsRequest(r)
	case "/v1/tunnel":
		return s.tunnelRequest(r)
	case "/v1/ssh/discovery":
		if e := method(r, "GET"); e != nil {
			return nil, e
		}
		return ssh.Discover(), nil
	case "/v1/task-profiles":
		return s.taskProfilesRequest(r)
	}
	return nil, errors.New("unsupported operation or HTTP method")
}
func (s *Server) remoteJSON(ctx context.Context, host, method, path string, v any) (any, error) {
	return s.remoteJSONHeaders(ctx, host, method, path, v, nil)
}
func (s *Server) remoteJSONBound(ctx context.Context, ss Session, method, path string, v any) (any, error) {
	if ss.RemoteBinding == "" || ss.InstanceID == "" || ss.RemoteSession == "" {
		return nil, errors.New("exact remote workspace pin required")
	}
	return s.remoteJSONHeaders(ctx, ss.HostID, method, path, v, map[string]string{"X-AXENRA-Expected-Instance": ss.InstanceID, "X-AXENRA-Expected-Workspace": ss.RemoteBinding, "X-AXENRA-Workspace-Session": ss.RemoteSession})
}
func (s *Server) remoteJSONHeaders(ctx context.Context, host, method, path string, v any, headers map[string]string) (any, error) {
	var body io.Reader
	if v != nil {
		b, e := json.Marshal(v)
		if e != nil {
			return nil, e
		}
		body = bytes.NewReader(b)
	}
	resp, e := s.SSH.DoWithHeaders(ctx, host, method, path, body, headers)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if e != nil {
		return nil, e
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("remote HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var out any
	e = json.Unmarshal(b, &out)
	return out, e
}
func (s *Server) verifyRemote(ctx context.Context, session Session) error {
	if session.HostID == "" {
		return nil
	}
	v, e := s.remoteJSON(ctx, session.HostID, "GET", "/v1/health", nil)
	if e != nil {
		return e
	}
	obj, ok := v.(map[string]any)
	if !ok || obj["instanceId"] != session.InstanceID || session.InstanceID == "" {
		return errors.New("remote daemon identity mismatch; re-enrollment required")
	}
	return nil
}
func (s *Server) filesRequest(r *http.Request) (any, error) {
	var p struct {
		Session          string `json:"session"`
		Action           string `json:"action"`
		Path             string `json:"path"`
		Content          string `json:"content"`
		ExpectedRevision string `json:"expectedRevision"`
		Destination      string `json:"destination"`
		After            string `json:"after"`
		Limit            int    `json:"limit"`
	}
	if e := method(r, "POST"); e != nil {
		return nil, e
	}
	if e := decode(r, &p); e != nil {
		return nil, e
	}
	session, ok := s.Config.Session(p.Session)
	if !ok {
		return nil, errors.New("unknown workspace")
	}
	if session.HostID != "" {
		if e := s.verifyRemote(r.Context(), session); e != nil {
			return nil, e
		}
		p.Session = session.RemoteSession
		return s.remoteJSONBound(r.Context(), session, "POST", "/v1/files", p)
	}
	w, e := s.Config.Workspace(p.Session)
	if e != nil {
		return nil, e
	}
	path, e := w.Path(p.Path, p.Action == "save" || p.Action == "mkdir")
	if e != nil {
		return nil, e
	}
	if s.privatePath(path) {
		return nil, errors.New("private controller state refused")
	}
	switch p.Action {
	case "list":
		return w.ListPage(p.Path, p.After, p.Limit)
	case "read":
		return w.Text(p.Path)
	case "save":
		return w.Save(p.Path, p.Content, p.ExpectedRevision)
	case "mkdir":
		return nil, w.Mkdir(p.Path)
	case "rename":
		dst, e := w.Path(p.Destination, true)
		if e != nil {
			return nil, e
		}
		if s.privatePath(dst) {
			return nil, errors.New("private destination refused")
		}
		return nil, w.Rename(p.Path, p.Destination, p.ExpectedRevision)
	}
	return nil, errors.New("unknown file action")
}
func (s *Server) jobsRequest(r *http.Request) (any, error) {
	q := r.URL.Query()
	sid := q.Get("session")
	if r.Method == "GET" {
		if session, ok := s.Config.Session(sid); ok && session.HostID != "" {
			if e := s.verifyRemote(r.Context(), session); e != nil {
				return nil, e
			}
			return s.remoteJSONBound(r.Context(), session, "GET", "/v1/jobs?session="+url.QueryEscape(session.RemoteSession), nil)
		}
		return s.Jobs.List(sid), nil
	}
	if r.Method == "DELETE" {
		if session, ok := s.Config.Session(sid); ok && session.HostID != "" {
			if e := s.verifyRemote(r.Context(), session); e != nil {
				return nil, e
			}
			return s.remoteJSONBound(r.Context(), session, "DELETE", "/v1/jobs?id="+url.QueryEscape(q.Get("id"))+"&session="+url.QueryEscape(session.RemoteSession), nil)
		}
		j, e := s.Jobs.Get(q.Get("id"))
		if e != nil {
			return nil, e
		}
		if sid == "" || j.Session != sid {
			return nil, errors.New("exact job workspace required")
		}
		return nil, s.Jobs.Cancel(j.ID)
	}
	if r.Method == "POST" {
		var p jobs.Spec
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		session, ok := s.Config.Session(p.Session)
		if !ok || !session.AllowExec {
			return nil, errors.New("explicit execution grant required")
		}
		if session.HostID != "" {
			if e := s.verifyRemote(r.Context(), session); e != nil {
				return nil, e
			}
			p.Session = session.RemoteSession
			return s.remoteJSONBound(r.Context(), session, "POST", "/v1/jobs", p)
		}
		w, e := s.Config.Workspace(p.Session)
		if e != nil {
			return nil, e
		}
		if s.privatePath(w.Root) {
			return nil, errors.New("private workspace refused")
		}
		return s.Jobs.Start(w, p)
	}
	return nil, errors.New("method not allowed")
}
func (s *Server) resolveAttachments(b chat.Binding, ids []string) ([]string, error) {
	out := []string{}
	for _, id := range ids {
		var a attachment
		if e := s.Store.Read("attachment-"+id, &a); e != nil {
			return nil, e
		}
		if a.ChatID != b.ID {
			return nil, errors.New("attachment belongs to another chat")
		}
		path := filepath.Join(s.Store.Root, "chat-uploads", id, a.Name)
		raw, e := os.ReadFile(path)
		if e != nil {
			return nil, e
		}
		if control.Hash(string(raw)) != a.SHA256 {
			return nil, errors.New("attachment content changed")
		}
		out = append(out, path)
	}
	return out, nil
}

type attachment struct {
	ID     string `json:"id"`
	ChatID string `json:"chatId"`
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int    `json:"size"`
}

func (s *Server) attachmentsRequest(r *http.Request) (any, error) {
	if e := method(r, "POST"); e != nil {
		return nil, e
	}
	var p struct {
		ChatID string `json:"chatId"`
		Name   string `json:"name"`
		Data   []byte `json:"data"`
	}
	if e := decode(r, &p); e != nil {
		return nil, e
	}
	if _, e := s.Chat.Get(p.ChatID); e != nil {
		return nil, e
	}
	if len(p.Data) > 8<<20 || len(p.Data) == 0 || len(p.Name) > 200 || strings.ContainsAny(p.Name, "\\/\x00") || p.Name == "." || p.Name == ".." || p.Name == "" {
		return nil, errors.New("attachment name and 1..8 MiB content required")
	}
	a := attachment{ID: store.ID(), ChatID: p.ChatID, Name: filepath.Base(p.Name), SHA256: control.Hash(string(p.Data)), Size: len(p.Data)}
	if e := store.Atomic(filepath.Join(s.Store.Root, "chat-uploads", a.ID, a.Name), p.Data, 0600); e != nil {
		return nil, e
	}
	return a, s.Store.Write("attachment-"+a.ID, a)
}
