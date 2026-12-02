// Package approval owns human authorizations. It has no model client or inference loop.
package approval

import (
	"axenra.local/app/internal/store"
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"
)

type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	ReadOnly    bool           `json:"readOnly"`
}
type Approval struct {
	ID        string         `json:"id"`
	RunID     string         `json:"runId"`
	Session   string         `json:"session"`
	Tool      string         `json:"tool"`
	Arguments map[string]any `json:"arguments"`
	Created   time.Time      `json:"created"`
	answered  bool
	answer    chan bool
}
type Manager struct {
	Store   *store.Store
	mu      sync.Mutex
	pending map[string]*Approval
	done    chan struct{}
	closed  bool
}

func NewManager(st *store.Store) *Manager {
	return &Manager{Store: st, pending: map[string]*Approval{}, done: make(chan struct{})}
}
func (m *Manager) Ask(ctx context.Context, run, sid, tool string, args map[string]any) error {
	b, e := json.Marshal(args)
	if e != nil {
		return e
	}
	var copied map[string]any
	if e = json.Unmarshal(b, &copied); e != nil {
		return e
	}
	a := &Approval{ID: store.ID(), RunID: run, Session: sid, Tool: tool, Arguments: copied, Created: time.Now().UTC(), answer: make(chan bool, 1)}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return errors.New("approval service closed")
	}
	if len(m.pending) >= 128 {
		m.mu.Unlock()
		return errors.New("approval budget exceeded")
	}
	m.pending[a.ID] = a
	m.mu.Unlock()
	defer func() { m.mu.Lock(); delete(m.pending, a.ID); m.mu.Unlock() }()
	if _, e = m.Store.Append(sid, "approval.requested", a); e != nil {
		return e
	}
	timer := time.NewTimer(5 * time.Minute)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-m.done:
		return errors.New("approval service closed")
	case <-timer.C:
		return errors.New("approval expired; denied")
	case yes := <-a.answer:
		if err := ctx.Err(); err != nil {
			return err
		}
		select {
		case <-m.done:
			return errors.New("approval service closed")
		default:
		}
		if !yes {
			return errors.New("user denied action")
		}
		return nil
	}
}
func (m *Manager) Approve(id string, yes bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.pending[id]
	if a == nil || a.answered {
		return errors.New("approval missing, expired or already answered")
	}
	if _, e := m.Store.Append(a.Session, "approval.answered", map[string]any{"id": id, "approved": yes}); e != nil {
		return e
	}
	a.answered = true
	a.answer <- yes
	return nil
}
func (m *Manager) Approvals() []Approval {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Approval{}
	for _, a := range m.pending {
		c := *a
		c.Arguments = nil
		raw, _ := json.Marshal(a.Arguments)
		_ = json.Unmarshal(raw, &c.Arguments)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

// Busy describes an internal inference owner: there is deliberately no such owner.
func (m *Manager) Busy(string) bool { return false }
func (m *Manager) Stop(sid string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.pending {
		if a.Session == sid && !a.answered {
			a.answered = true
			a.answer <- false
		}
	}
	return nil
}
func (m *Manager) DeleteSession(sid string) error { return m.Stop(sid) }
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.closed {
		m.closed = true
		close(m.done)
	}
}
