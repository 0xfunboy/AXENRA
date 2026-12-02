package server

import (
	"axenra.local/app/internal/store"
	"errors"
	"net/http"
	"os"
	"sort"
	"time"
)

type taskProfile struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Goal         string    `json:"goal"`
	Instructions string    `json:"instructions"`
	Knowledge    string    `json:"knowledge"`
	Revision     uint64    `json:"revision"`
	Updated      time.Time `json:"updated"`
}

func (s *Server) taskProfilesRequest(r *http.Request) (any, error) {
	// Serialize read-modify-write with the server configuration mutex, not user files.
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	profiles := map[string]taskProfile{}
	if e := s.Store.Read("task-profiles", &profiles); e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	if r.Method == "GET" {
		out := []taskProfile{}
		for _, p := range profiles {
			out = append(out, p)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
		return out, nil
	}
	if r.Method == "DELETE" {
		id := r.URL.Query().Get("id")
		if _, ok := profiles[id]; !ok {
			return nil, errors.New("profile not found")
		}
		delete(profiles, id)
		return nil, s.Store.Write("task-profiles", profiles)
	}
	if r.Method == "POST" || r.Method == "PUT" {
		var p taskProfile
		if e := decode(r, &p); e != nil {
			return nil, e
		}
		if p.ID == "" {
			p.ID = store.ID()
		}
		if !store.ValidID(p.ID) || len(p.Name) == 0 || len(p.Name) > 160 || len(p.Goal)+len(p.Instructions)+len(p.Knowledge) > 50000 {
			return nil, errors.New("invalid task profile")
		}
		if old, ok := profiles[p.ID]; ok {
			if old.Revision != p.Revision {
				return nil, errors.New("profile revision conflict")
			}
		} else if p.Revision != 0 {
			return nil, errors.New("profile missing")
		}
		p.Revision++
		p.Updated = time.Now().UTC()
		profiles[p.ID] = p
		if len(profiles) > 1000 {
			return nil, errors.New("profile budget exceeded")
		}
		return p, s.Store.Write("task-profiles", profiles)
	}
	return nil, errors.New("unsupported profile method")
}
