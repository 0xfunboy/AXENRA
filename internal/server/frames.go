package server

import (
	"errors"
	"net/http"
)

func (s *Server) frameSession(sid, taskID string) (string, error) {
	if _, ok := s.Config.Session(sid); !ok {
		return "", errors.New("registered workspace required")
	}
	if taskID == "" {
		return sid, nil
	}
	t, e := s.Tasks.Get(taskID)
	if e != nil {
		return "", e
	}
	if t.Session != sid || t.State == "closed" || t.State == "queued" || t.State == "interrupted" {
		return "", errors.New("task is not open in this workspace")
	}
	return t.BrowserSession, nil
}
func (s *Server) frameRequest(r *http.Request) (any, error) {
	if r.URL.Path == "/v1/browser/frame" {
		if e := method(r, "GET"); e != nil {
			return nil, e
		}
		q := r.URL.Query()
		sid, e := s.frameSession(q.Get("session"), q.Get("taskId"))
		if e != nil {
			return nil, e
		}
		return s.Engine.Frame(r.Context(), sid, q.Get("tab"))
	}
	if e := method(r, "POST"); e != nil {
		return nil, e
	}
	var p struct {
		Session   string         `json:"session"`
		TaskID    string         `json:"taskId,omitempty"`
		FrameID   string         `json:"frameId"`
		Arguments map[string]any `json:"arguments"`
	}
	if e := decode(r, &p); e != nil {
		return nil, e
	}
	sid, e := s.frameSession(p.Session, p.TaskID)
	if e != nil {
		return nil, e
	}
	if p.TaskID != "" {
		if _, e = s.Tasks.Invalidate(p.TaskID, "manual frame interaction invalidates prior task evidence"); e != nil {
			return nil, e
		}
	}
	return s.Engine.FrameInput(r.Context(), sid, p.FrameID, p.Arguments)
}
