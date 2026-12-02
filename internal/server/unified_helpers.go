package server

import (
	"axenra.local/app/internal/browser"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"strings"
)

func newChatTransport(opts Options, root string) browser.Transport {
	return browser.NewManaged(browser.ManagedOptions{Executable: opts.Chromium, Root: filepath.Join(root, "chat-browser"), Headless: opts.Headless, NoSandboxForTest: opts.NoSandboxForTest})
}
func validateConnectorURL(raw string) (string, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", errors.New("public HTTPS origin required, no credentials, path, query or fragment")
	}
	return strings.TrimSuffix(raw, "/"), nil
}
func sessionDigest(v Session) string { b, _ := json.Marshal(v); return digest(string(b)) }

// Existing bound roots cannot change underneath admitted messages or MCP tools.
func (s *Server) checkSessionChange(v Session) error {
	old, ok := s.Config.Session(v.ID)
	if !ok && strings.HasPrefix(v.ID, "task-") {
		return errors.New("task- is a reserved browser namespace")
	}
	if !ok || sessionDigest(old) == sessionDigest(v) {
		return nil
	}
	if s.Desktop != nil {
		for _, b := range s.Desktop.Bindings() {
			if b.Session == v.ID {
				return errors.New("unbind the desktop before changing its workspace target")
			}
		}
	}
	if s.Tasks != nil {
		for _, t := range s.Tasks.List(v.ID) {
			if t.State != "closed" {
				return errors.New("workspace has outstanding browser tasks; close them before retargeting")
			}
		}
	}
	for _, b := range s.Chat.List() {
		if b.AllowsSession(v.ID) {
			return errors.New("workspace is bound to a chat; delete/rebind explicitly before changing its target")
		}
	}
	return nil
}

func (s *Server) checkConfigurationRemoval(next Config) error {
	keep := map[string]bool{}
	for _, ss := range next.Sessions {
		keep[ss.ID] = true
	}
	for _, t := range s.Tasks.List("") {
		if !keep[t.Session] {
			return errors.New("task registry references this workspace; configuration removal refused")
		}
	}
	for _, b := range s.Desktop.Bindings() {
		if !keep[b.Session] {
			return errors.New("unbind dedicated desktops before configuration removal")
		}
	}
	for _, ss := range s.Config.Get().Sessions {
		if !keep[ss.ID] {
			return errors.New("remove workspaces through the explicit session deletion endpoint, not configuration replacement")
		}
	}
	return nil
}

// A parent takeover revokes every owned task context. Child grants are not
// implicitly restored when the parent later enables tools again.
func (s *Server) controlWorkspace(sid, owner string) (browser.Control, error) {
	if owner == "human" {
		_ = s.Approvals.Stop(sid)
	}
	c, e := s.Engine.Control(sid, owner)
	if e != nil || owner != "human" {
		return c, e
	}
	if s.Desktop != nil {
		s.Desktop.Revoke(sid)
	}
	for _, t := range s.Tasks.List(sid) {
		if t.State != "closed" {
			_, ce := s.Engine.Control(t.BrowserSession, "human")
			if ce != nil {
				return c, ce
			}
			if _, ce = s.Tasks.Invalidate(t.ID, "parent workspace taken over by human"); ce != nil {
				return c, ce
			}
		}
	}
	return c, nil
}
