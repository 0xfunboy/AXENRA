package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"runtime"
	"time"

	"axenra.local/app/internal/desktopview"
	"axenra.local/app/internal/ssh"
	"axenra.local/app/internal/wsstream"
)

func (s *Server) initDesktops() error {
	s.Desktop = desktopview.New()
	var bindings []desktopview.Binding
	if e := s.Store.Read("desktop-bindings", &bindings); e != nil && !os.IsNotExist(e) {
		return e
	}
	for _, b := range bindings {
		if _, ok := s.Config.Session(b.Session); !ok {
			return errors.New("desktop binding references an unregistered workspace")
		}
		if e := s.Desktop.Bind(b); e != nil {
			return e
		}
	}
	return nil
}
func (s *Server) machineRequest(r *http.Request) (any, error) {
	switch r.URL.Path {
	case "/v1/machines":
		if e := method(r, "GET"); e != nil {
			return nil, e
		}
		var memory runtime.MemStats
		runtime.ReadMemStats(&memory)
		states := map[string]ssh.Status{}
		for _, st := range s.SSH.Status() {
			states[st.ID] = st
		}
		machines := []map[string]any{{"id": "controller", "name": "Local controller", "kind": "local", "state": "connected", "instanceId": s.InstanceID, "os": runtime.GOOS, "arch": runtime.GOARCH, "logicalCPUs": runtime.NumCPU(), "goHeapBytes": memory.HeapAlloc, "goGoroutines": runtime.NumGoroutine(), "memoryScope": "this Go process, not total host memory"}}
		for _, host := range s.Config.Get().Hosts {
			state := "not_connected"
			if v, ok := states[host.ID]; ok {
				state = v.State
			}
			machines = append(machines, map[string]any{"id": host.ID, "name": host.Alias, "kind": "ssh", "state": state, "instanceId": host.InstanceID, "telemetry": "Not probed. A configured identity is not a fresh remote health check."})
		}
		return map[string]any{"observedAt": time.Now().UTC(), "machines": machines, "desktops": s.Desktop.Bindings(), "browserSessions": s.Engine.SessionIDs(), "note": "Inventory is passive: it does not start browsers, connect SSH or inspect remote files."}, nil
	case "/v1/machines/desktops":
		s.desktopMu.Lock()
		defer s.desktopMu.Unlock()
		if r.Method == "GET" {
			return s.Desktop.Bindings(), nil
		}
		if r.Method == "DELETE" {
			sid := r.URL.Query().Get("session")
			if sid == "" {
				return nil, errors.New("session required")
			}
			next := []desktopview.Binding{}
			for _, b := range s.Desktop.Bindings() {
				if b.Session != sid {
					next = append(next, b)
				}
			}
			if e := s.Store.Write("desktop-bindings", next); e != nil {
				return nil, e
			}
			s.Desktop.Unbind(sid)
			return map[string]bool{"removed": true}, nil
		}
		if e := method(r, "PUT"); e != nil {
			return nil, e
		}
		var b desktopview.Binding
		if e := decode(r, &b); e != nil {
			return nil, e
		}
		if _, ok := s.Config.Session(b.Session); !ok {
			return nil, errors.New("register the workspace first")
		}
		if e := desktopview.Validate(b); e != nil {
			return nil, e
		}
		next := []desktopview.Binding{}
		for _, old := range s.Desktop.Bindings() {
			if old.Session != b.Session {
				next = append(next, old)
			}
		}
		next = append(next, b)
		if len(next) > 64 {
			return nil, errors.New("desktop binding budget exceeded")
		}
		if e := s.Store.Write("desktop-bindings", next); e != nil {
			return nil, e
		}
		if e := s.Desktop.Bind(b); e != nil {
			return nil, e
		}
		_, _ = s.Store.Append(b.Session, "desktop.bound", map[string]any{"dedicatedAcknowledged": true})
		return b, nil
	case "/v1/machines/ticket":
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		var p struct {
			Session     string `json:"session"`
			Interactive bool   `json:"interactive"`
			Acknowledge bool   `json:"acknowledge"`
		}
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		if _, ok := s.Config.Session(p.Session); !ok {
			return nil, errors.New("unknown workspace")
		}
		if p.Interactive {
			if !p.Acknowledge {
				return nil, errors.New("explicit approval for keyboard and pointer control required")
			}
			if _, e := s.controlWorkspace(p.Session, "human"); e != nil {
				return nil, e
			}
		}
		t, e := s.Desktop.MintForOrigin(p.Session, p.Interactive, "http://"+r.Host)
		if e != nil {
			return nil, e
		}
		_, _ = s.Store.Append(p.Session, "desktop.ticket", map[string]any{"interactive": p.Interactive, "expires": t.Expires})
		return map[string]any{"ticket": t.Token, "expires": t.Expires, "interactive": p.Interactive, "leaseSeconds": 900, "path": "/v1/machines/stream", "note": "One-use ticket. Clipboard disabled. No inference or agent desktop access is granted."}, nil
	case "/v1/machines/revoke":
		if e := method(r, "POST"); e != nil {
			return nil, e
		}
		var p struct {
			Session string `json:"session"`
		}
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		if _, ok := s.Config.Session(p.Session); !ok {
			return nil, errors.New("unknown workspace")
		}
		s.Desktop.Revoke(p.Session)
		return map[string]bool{"revoked": true}, nil
	}
	return nil, errors.New("unknown machine route")
}
func (s *Server) desktopStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" || r.Header.Get("Upgrade") != "websocket" {
		failHTTP(w, 400, errors.New("WebSocket upgrade required"))
		return
	}
	t, e := s.Desktop.Consume(r.URL.Query().Get("ticket"))
	if e != nil {
		failHTTP(w, 401, e)
		return
	}
	if !desktopview.OriginMatches(t, r.Header.Get("Origin")) {
		failHTTP(w, 403, errors.New("desktop ticket origin mismatch"))
		return
	}
	before, e := s.Engine.Control(t.Session, "")
	if e != nil || t.Interactive && before.Owner != "human" {
		failHTTP(w, 409, errors.New("desktop control changed before connection"))
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	conn, e := wsstream.Upgrade(w, r)
	if e != nil {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	_ = s.Desktop.Serve(ctx, conn, t, func() (func() bool, error) {
		return func() bool {
			c, ce := s.Engine.Control(t.Session, "")
			return ce == nil && c.Owner == "human" && c.Epoch == before.Epoch
		}, nil
	})
}
