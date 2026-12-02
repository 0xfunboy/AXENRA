package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

// enrollRemote records the exact remote workspace definition, not only its daemon.
// Enrollment never rewrites a previously pinned definition behind a conversation.
func (s *Server) enrollRemote(ctx context.Context, ss *Session) error {
	if e := s.verifyRemote(ctx, *ss); e != nil {
		return e
	}
	v, e := s.remoteJSON(ctx, ss.HostID, "GET", "/v1/sessions", nil)
	if e != nil {
		return e
	}
	b, _ := json.Marshal(v)
	var sessions []Session
	if e = json.Unmarshal(b, &sessions); e != nil {
		return e
	}
	for _, remote := range sessions {
		if remote.ID == ss.RemoteSession {
			if remote.HostID != "" {
				return errors.New("nested remote workspace not allowed")
			}
			pin := sessionDigest(remote)
			if ss.RemoteBinding != "" && ss.RemoteBinding != pin {
				return errors.New("remote workspace changed; create an explicitly reviewed new binding")
			}
			ss.RemoteBinding = pin
			return nil
		}
	}
	return errors.New("remote workspace ID is not registered")
}

// The existing file, Git, project and transfer protocols are reused on the selected
// remote daemon. The caller cannot supply an arbitrary HTTP forwarding destination.
func (s *Server) forwardWorkspaceRoute(r *http.Request) (bool, any, error) {
	p := r.URL.Path
	if p != "/v1/git" && p != "/v1/projects/atp" && p != "/v1/projects/github" && !strings.HasPrefix(p, "/v1/transfers") {
		return false, nil, nil
	}
	q := r.URL.Query()
	sid := q.Get("session")
	var body map[string]any
	if r.Method == "POST" {
		raw, e := io.ReadAll(io.LimitReader(r.Body, (16<<20)+1))
		if e != nil {
			return true, nil, e
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		if len(raw) > 16<<20 {
			return true, nil, errors.New("request too large")
		}
		if e = json.Unmarshal(raw, &body); e != nil {
			return true, nil, e
		}
		if v, ok := body["session"].(string); ok {
			sid = v
		}
	}
	ss, ok := s.Config.Session(sid)
	if !ok || ss.HostID == "" {
		return false, nil, nil
	}
	if ss.RemoteBinding == "" {
		return true, nil, errors.New("remote workspace needs exact binding enrollment")
	}
	if e := s.verifyRemote(r.Context(), ss); e != nil {
		return true, nil, e
	}
	if body != nil {
		body["session"] = ss.RemoteSession
	}
	if q.Get("session") != "" {
		q.Set("session", ss.RemoteSession)
	}
	target := p
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	v, e := s.remoteJSONBound(r.Context(), ss, r.Method, target, body)
	return true, v, e
}
