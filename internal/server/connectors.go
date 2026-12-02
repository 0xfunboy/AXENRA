package server

import (
	"axenra.local/app/internal/identity"
	"axenra.local/app/internal/store"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PublicMCP is a separate tools-only handler. NEVER forward /v1/ or the UI here.
// A stable 256-bit capability URL is equivalent to a bearer secret. TLS is supplied
// by the user's reverse proxy or outbound tunnel, not by exposing the admin listener.
func (s *Server) PublicMCP(w http.ResponseWriter, r *http.Request) {
	s.sessionLifecycle.RLock()
	defer s.sessionLifecycle.RUnlock()
	identity.SetHeader(w.Header(), "Instance", s.InstanceID)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Header.Get("Origin") != "" {
		failHTTP(w, 403, errors.New("browser-origin requests are not MCP client requests"))
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/mcp/")
	if !strings.HasPrefix(r.URL.Path, "/mcp/") || len(path) != 64 || r.URL.RawQuery != "" {
		http.NotFound(w, r)
		return
	}
	hash := digest(path)
	s.mu.Lock()
	sc, ok := s.scopes[hash]
	s.mu.Unlock()
	if !ok {
		failHTTP(w, 401, errors.New("invalid or revoked connector"))
		return
	}
	if sc.BindingDigest != "" {
		ss, exists := s.Config.Session(sc.Session)
		if !exists || sessionDigest(ss) != sc.BindingDigest {
			failHTTP(w, 403, errors.New("connector binding changed; recreate after review"))
			return
		}
	}
	for sid, pin := range sc.SessionDigests {
		ss, ok := s.Config.Session(sid)
		if !ok || sessionDigest(ss) != pin {
			failHTTP(w, 403, errors.New("authorized workspace changed; connector revoked by binding guard"))
			return
		}
	}
	if sc.ChatID != "" {
		b, e := s.Chat.Get(sc.ChatID)
		if e != nil || b.Session != sc.Session || !sameSessions(b.Sessions(), sc.AllowedSessions) {
			failHTTP(w, 403, errors.New("conversation binding no longer exists"))
			return
		}
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		failHTTP(w, 429, errors.New("request budget exceeded"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	s.handleMCP(w, r, credential{Session: sc.Session, Hash: hash})
}
func (s *Server) connectorsRequest(r *http.Request) (any, error) {
	if r.Method == "GET" {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []map[string]any{}
		for _, sc := range s.scopes {
			if sc.ChatID != "" {
				out = append(out, map[string]any{"id": sc.ID, "chatId": sc.ChatID, "session": sc.Session, "label": sc.Label, "created": sc.Created, "secretFile": filepath.Join(s.Store.Root, "connectors", sc.ID+".txt")})
			}
		}
		return out, nil
	}
	if r.Method == "DELETE" {
		id := r.URL.Query().Get("id")
		s.mu.Lock()
		defer s.mu.Unlock()
		for h, sc := range s.scopes {
			if sc.ID == id {
				delete(s.scopes, h)
				saved := []scope{}
				for _, v := range s.scopes {
					saved = append(saved, v)
				}
				if e := s.Store.Write("token-scopes", saved); e != nil {
					s.scopes[h] = sc
					return nil, e
				}
				_ = os.Remove(filepath.Join(s.Store.Root, "connectors", id+".txt"))
				return map[string]bool{"revoked": true}, nil
			}
		}
		return nil, errors.New("connector not found")
	}
	if r.Method != "POST" {
		return nil, errors.New("GET, POST or DELETE required")
	}
	var p struct {
		ChatID  string `json:"chatId"`
		Label   string `json:"label"`
		BaseURL string `json:"baseUrl"`
	}
	if e := decode(r, &p); e != nil {
		return nil, e
	}
	b, e := s.Chat.Get(p.ChatID)
	if e != nil {
		return nil, e
	}
	ss, ok := s.Config.Session(b.Session)
	if !ok {
		return nil, errors.New("workspace session not found")
	}
	base, e := validateConnectorURL(p.BaseURL)
	if e != nil {
		return nil, e
	}
	pins := map[string]string{}
	for _, sid := range b.Sessions() {
		ss, ok := s.Config.Session(sid)
		if !ok {
			return nil, errors.New("workspace disappeared")
		}
		pins[sid] = sessionDigest(ss)
	}
	token := secret()
	sc := scope{ID: store.ID(), Hash: digest(token), Session: b.Session, ChatID: b.ID, Label: p.Label, Created: time.Now().UTC(), BindingDigest: sessionDigest(ss), AllowedSessions: b.Sessions(), SessionDigests: pins}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.scopes) >= 256 {
		return nil, errors.New("connector budget exceeded")
	}
	s.scopes[sc.Hash] = sc
	saved := []scope{}
	for _, v := range s.scopes {
		saved = append(saved, v)
	}
	if e = s.Store.Write("token-scopes", saved); e != nil {
		delete(s.scopes, sc.Hash)
		return nil, e
	}
	endpoint := base + "/mcp/" + token
	file := filepath.Join(s.Store.Root, "connectors", sc.ID+".txt")
	if e = store.Atomic(file, []byte(endpoint+"\n"), 0600); e != nil {
		return nil, e
	}
	return map[string]any{"id": sc.ID, "url": endpoint, "secretFile": file, "stableAcrossRestart": true, "configuredInChatGPT": false, "next": "Add this MCP URL to the ordinary ChatGPT chat. Opening the browser does not install or authorize the connector."}, nil
}

func sameSessions(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := map[string]bool{}
	for _, s := range a {
		set[s] = true
	}
	for _, s := range b {
		if !set[s] {
			return false
		}
	}
	return true
}
