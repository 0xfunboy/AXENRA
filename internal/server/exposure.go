package server

import (
	"errors"
	"net/http"
	"os"
)

// Full is the compatibility default. Compact changes both discovery and dispatch;
// guessing a hidden primitive name must not bypass the published contract.
func (s *Server) initExposure() error {
	mode := "full"
	if e := s.Store.Read("mcp-surface", &mode); e != nil && !os.IsNotExist(e) {
		return e
	}
	if mode != "full" && mode != "compact" {
		return errors.New("invalid MCP surface")
	}
	s.mcpSurface = mode
	return nil
}
func (s *Server) published(name string) bool {
	s.mu.Lock()
	mode := s.mcpSurface
	s.mu.Unlock()
	return mode != "compact" || !primitive(name)
}
func (s *Server) exposureRequest(r *http.Request) (any, error) {
	if r.Method == "PUT" {
		var p struct {
			Mode string `json:"mode"`
		}
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		if p.Mode != "full" && p.Mode != "compact" {
			return nil, errors.New("mode must be full or compact")
		}
		s.mu.Lock()
		if e := s.Store.Write("mcp-surface", p.Mode); e != nil {
			s.mu.Unlock()
			return nil, e
		}
		s.mcpSurface = p.Mode
		s.mcpSessions = map[string]mcpSession{}
		s.mu.Unlock()
	} else if r.Method != "GET" {
		return nil, errors.New("GET or PUT required")
	}
	s.mu.Lock()
	mode := s.mcpSurface
	s.mu.Unlock()
	count := 0
	for _, t := range s.Tools() {
		if t.Name != "profile-import" && t.Name != "computer-use" && s.published(t.Name) {
			count++
		}
	}
	return map[string]any{"mode": mode, "publishedBaseTools": count, "compatibilityDefault": "full", "changedSessions": "MCP sessions are invalidated on PUT; reinitialize the connector after changing mode."}, nil
}
