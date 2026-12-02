package server

import (
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/scrypt"
)

type adminCredentials struct {
	Username     string `json:"username"`
	PasswordHash string `json:"passwordHash"`
}

func verifySvoloAdmin(username, password string) bool {
	if password == "" {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	paths := []string{
		filepath.Join(home, ".config", "axenra", "web-admin.json"),
		filepath.Join(home, ".config", "svolo", "web-admin.json"),
	}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var a adminCredentials
		if err := json.Unmarshal(b, &a); err != nil {
			continue
		}
		if username != "" && !strings.EqualFold(username, a.Username) {
			continue
		}
		parts := strings.Split(a.PasswordHash, "$")
		if len(parts) != 6 || parts[0] != "scrypt" {
			continue
		}
		n, err := strconv.Atoi(parts[1])
		if err != nil {
			continue
		}
		r, err := strconv.Atoi(parts[2])
		if err != nil {
			continue
		}
		pVal, err := strconv.Atoi(parts[3])
		if err != nil {
			continue
		}
		salt, err := hex.DecodeString(parts[4])
		if err != nil {
			continue
		}
		expected, err := hex.DecodeString(parts[5])
		if err != nil {
			continue
		}
		derived, err := scrypt.Key([]byte(password), salt, n, r, pVal, len(expected))
		if err != nil {
			continue
		}
		if subtle.ConstantTimeCompare(derived, expected) == 1 {
			return true
		}
	}
	return false
}

func isUnifiedPath(p string) bool {
	switch p {
	case "/v1/tunnel", "/v1/ssh/discovery", "/v1/ssh/health", "/v1/inputs/dismiss", "/v1/chats", "/v1/inputs", "/v1/readiness", "/v1/ensure", "/v1/chats/stop", "/v1/chats/control", "/v1/chats/focus", "/v1/chats/view", "/v1/chats/input", "/v1/inputs/reconcile", "/v1/grants", "/v1/ssh/import", "/v1/ssh/resolve", "/v1/ssh/sessions", "/v1/ssh/register-session", "/v1/files", "/v1/jobs", "/v1/attachments", "/v1/connectors", "/v1/task-profiles":
		return true
	}
	return false
}
func (s *Server) uiTicket(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	ticket := secret()
	s.uiMu.Lock()
	for id, exp := range s.uiTickets {
		if time.Now().After(exp) {
			delete(s.uiTickets, id)
		}
	}
	if len(s.uiTickets) >= 32 {
		s.uiMu.Unlock()
		failHTTP(w, 429, errors.New("ticket limit"))
		return
	}
	s.uiTickets[digest(ticket)] = time.Now().Add(time.Minute)
	s.uiMu.Unlock()
	jsonOut(w, 200, map[string]any{"ticket": ticket, "expiresIn": 60})
}
func (s *Server) uiLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var p struct {
		Ticket   string `json:"ticket"`
		Token    string `json:"token"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if e := decode(r, &p); e != nil {
		failHTTP(w, 400, e)
		return
	}
	valid := false
	s.uiMu.Lock()
	if p.Ticket != "" {
		h := digest(p.Ticket)
		exp, ok := s.uiTickets[h]
		valid = ok && time.Now().Before(exp)
		delete(s.uiTickets, h)
	}
	tokenToCheck := p.Token
	if tokenToCheck == "" {
		tokenToCheck = p.Password
	}
	if !valid && len(tokenToCheck) >= 32 && subtle.ConstantTimeCompare([]byte(tokenToCheck), []byte(s.Token)) == 1 {
		valid = true
	}
	if !valid && (p.Password != "" || p.Token != "") {
		pass := p.Password
		if pass == "" {
			pass = p.Token
		}
		if verifySvoloAdmin(p.Username, pass) {
			valid = true
		}
	}
	if !valid {
		s.uiMu.Unlock()
		failHTTP(w, 401, errors.New("invalid or expired local login"))
		return
	}
	for id, exp := range s.uiSessions {
		if time.Now().After(exp) {
			delete(s.uiSessions, id)
		}
	}
	if len(s.uiSessions) >= 32 {
		s.uiMu.Unlock()
		failHTTP(w, 429, errors.New("UI session budget exceeded"))
		return
	}
	token := secret()
	s.uiSessions[digest(token)] = time.Now().Add(12 * time.Hour)
	s.uiMu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "axenra_session", Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 12 * 60 * 60})
	jsonOut(w, 200, map[string]bool{"authenticated": true})
}
