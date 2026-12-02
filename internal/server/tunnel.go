package server

import (
	"axenra.local/app/internal/tunnel"
	"errors"
	"net/http"
)

func (s *Server) tunnelRequest(r *http.Request) (any, error) {
	if r.Method == "GET" {
		return s.Tunnel.Status(), nil
	}
	if e := method(r, "POST"); e != nil {
		return nil, e
	}
	var p struct {
		Action string        `json:"action"`
		Config tunnel.Config `json:"config"`
		Digest string        `json:"digest"`
	}
	if e := decode(r, &p); e != nil {
		return nil, e
	}
	switch p.Action {
	case "preview":
		return s.Tunnel.Preview(p.Config)
	case "apply":
		return s.Tunnel.Apply(p.Config, p.Digest)
	case "start":
		if e := s.Tunnel.Start(); e != nil {
			return nil, e
		}
		return s.Tunnel.Status(), nil
	case "stop":
		if e := s.Tunnel.Stop(); e != nil {
			return nil, e
		}
		return s.Tunnel.Status(), nil
	}
	return nil, errors.New("unknown tunnel operation")
}
