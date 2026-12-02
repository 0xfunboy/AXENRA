// Package jobs persists explicit user/approved process jobs; uncertainty never replays.
package jobs

import (
	"axenra.local/app/internal/store"
	"axenra.local/app/internal/workspace"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"
)

type Spec struct {
	ID      string   `json:"id"`
	Session string   `json:"session"`
	Program string   `json:"program"`
	Args    []string `json:"args"`
	Seconds int      `json:"seconds"`
}
type Job struct {
	Spec
	Digest   string           `json:"digest"`
	Root     string           `json:"root"`
	State    string           `json:"state"`
	Result   workspace.Result `json:"result"`
	Error    string           `json:"error,omitempty"`
	Started  time.Time        `json:"started"`
	Finished time.Time        `json:"finished,omitempty"`
}
type Manager struct {
	mu      sync.Mutex
	st      *store.Store
	jobs    map[string]Job
	cancels map[string]context.CancelFunc
	wg      sync.WaitGroup
	closed  bool
}

func New(st *store.Store) (*Manager, error) {
	m := &Manager{st: st, jobs: map[string]Job{}, cancels: map[string]context.CancelFunc{}}
	if e := st.Read("process-jobs", &m.jobs); e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	if m.jobs == nil {
		m.jobs = map[string]Job{}
	}
	for id, j := range m.jobs {
		if j.State == "running" || j.State == "cancel_requested" {
			j.State = "unconfirmed"
			j.Error = "Daemon restarted; inspect remote OS process state. Nothing replayed."
			m.jobs[id] = j
		}
	}
	return m, m.st.Write("process-jobs", m.jobs)
}
func (m *Manager) Start(w workspace.Workspace, s Spec) (Job, error) {
	s.Args = append([]string(nil), s.Args...)
	if !store.ValidID(s.ID) || !store.ValidID(s.Session) || s.Program == "" || s.Seconds < 1 || s.Seconds > 600 || len(s.Args) > 256 {
		return Job{}, errors.New("job ID, session, program and 1..600 seconds required")
	}
	b, _ := json.Marshal(s)
	h := sha256.Sum256(append(b, []byte(w.Root)...))
	d := hex.EncodeToString(h[:])
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return Job{}, errors.New("job service closed")
	}
	if old, ok := m.jobs[s.ID]; ok {
		if old.Digest != d {
			return old, errors.New("job ID conflict")
		}
		return old, nil
	}
	if len(m.cancels) >= 8 || len(m.jobs) >= 500 {
		return Job{}, errors.New("job budget exceeded")
	}
	j := Job{Spec: s, Digest: d, Root: w.Root, State: "running", Started: time.Now().UTC()}
	m.jobs[j.ID] = j
	if e := m.st.Write("process-jobs", m.jobs); e != nil {
		delete(m.jobs, j.ID)
		return j, e
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancels[j.ID] = cancel
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		result, e := w.Execute(ctx, s.Program, s.Args, s.Seconds)
		m.mu.Lock()
		defer m.mu.Unlock()
		done := m.jobs[j.ID]
		done.Result = result
		done.Finished = time.Now().UTC()
		if e != nil {
			done.State = "failed"
			done.Error = e.Error()
			if ctx.Err() != nil {
				done.State = "cancelled"
			}
		} else if result.ExitCode != 0 {
			done.State = "failed"
			done.Error = fmt.Sprintf("Process exited with status %d", result.ExitCode)
		} else {
			done.State = "completed"
		}
		m.jobs[j.ID] = done
		delete(m.cancels, j.ID)
		if pe := m.st.Write("process-jobs", m.jobs); pe != nil {
			done.State = "unconfirmed"
			done.Error = "Process returned but outcome persistence failed: " + pe.Error()
			m.jobs[j.ID] = done
		}
	}()
	return j, nil
}
func (m *Manager) Get(id string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return j, errors.New("job not found")
	}
	return j, nil
}
func (m *Manager) List(sid string) []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Job{}
	for _, j := range m.jobs {
		if sid == "" || j.Session == sid {
			out = append(out, j)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
}
func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return errors.New("unknown job")
	}
	c := m.cancels[id]
	if c == nil {
		return errors.New("job is not locally cancellable; inspect status")
	}
	j.State = "cancel_requested"
	m.jobs[id] = j
	if e := m.st.Write("process-jobs", m.jobs); e != nil {
		return e
	}
	c()
	return nil
}
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	for _, c := range m.cancels {
		c()
	}
	m.mu.Unlock()
	m.wg.Wait()
}
