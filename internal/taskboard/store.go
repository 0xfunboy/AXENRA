// Package taskboard tracks browser work independently from chat delivery.
// Records are committed before side effects. A crashed or timed-out operation
// is never replayed just because its response was lost.
package taskboard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"axenra.local/app/internal/browser"
	"axenra.local/app/internal/store"
)

var ErrConflict = errors.New("task revision or state changed; refresh before acting")
var ErrNotFound = errors.New("task not found")
var ErrUncertain = errors.New("previous operation has an uncertain outcome; inspect, do not resend")

const MaxTasks = 256
const MaxReceipts = 256

type Check struct {
	Kind       string `json:"kind"`
	Expected   string `json:"expected,omitempty"`
	Target     string `json:"target,omitempty"`
	ArtifactID string `json:"artifactId,omitempty"`
}
type Evidence struct {
	Check      Check     `json:"check"`
	Passed     bool      `json:"passed"`
	Detail     string    `json:"detail"`
	At         time.Time `json:"at"`
	Generation uint64    `json:"generation"`
}
type Receipt struct {
	ID          string     `json:"id"`
	Fingerprint string     `json:"fingerprint"`
	Action      string     `json:"action"`
	State       string     `json:"state"`
	Error       string     `json:"error,omitempty"`
	Started     time.Time  `json:"started"`
	Finished    *time.Time `json:"finished,omitempty"`
}
type Definition struct {
	ID      string  `json:"id"`
	Session string  `json:"session"`
	Title   string  `json:"title"`
	URL     string  `json:"url"`
	Checks  []Check `json:"checks"`
}
type Verification struct {
	At         time.Time  `json:"at"`
	Generation uint64     `json:"generation"`
	Evidence   []Evidence `json:"evidence"`
}
type Task struct {
	Definition
	Archived       bool           `json:"archived,omitempty"`
	History        []Verification `json:"verificationHistory,omitempty"`
	BrowserSession string         `json:"browserSession"`
	Revision       uint64         `json:"revision"`
	Generation     uint64         `json:"generation"`
	State          string         `json:"state"`
	Tab            string         `json:"tab,omitempty"`
	Created        time.Time      `json:"created"`
	Updated        time.Time      `json:"updated"`
	Evidence       []Evidence     `json:"evidence"`
	Receipts       []Receipt      `json:"receipts"`
	VerifiedAt     *time.Time     `json:"verifiedAt,omitempty"`
}
type database struct {
	Version int             `json:"version"`
	Tasks   map[string]Task `json:"tasks"`
}
type Manager struct {
	mu sync.Mutex
	st *store.Store
	db database
}
type Lease struct {
	Task        Task
	RequestID   string
	Fingerprint string
	Action      string
}
type Outcome struct {
	Tab      string
	Evidence []Evidence
	Err      error
}

func New(st *store.Store) (*Manager, error) {
	m := &Manager{st: st, db: database{Version: 1, Tasks: map[string]Task{}}}
	if e := st.Read("browser-tasks", &m.db); e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	if m.db.Version != 1 || m.db.Tasks == nil || len(m.db.Tasks) > MaxTasks {
		return nil, errors.New("invalid task registry")
	}
	changed := false
	for id, t := range m.db.Tasks {
		if e := Validate(t.Definition); e != nil || id != t.ID || t.BrowserSession != "task-"+t.ID || len(t.Receipts) > MaxReceipts || len(t.History) > 16 {
			return nil, errors.New("invalid persisted task")
		}
		if t.State != "queued" && t.State != "closed" {
			t.State = "interrupted"
			t.Revision++
			t.Generation++
			t.Updated = time.Now().UTC()
			t.VerifiedAt = nil
			t.Evidence = nil
			for i := range t.Receipts {
				if t.Receipts[i].State == "pending" {
					t.Receipts[i].State = "unconfirmed"
					t.Receipts[i].Error = "controller restarted; no automatic replay"
				}
			}
			m.db.Tasks[id] = t
			changed = true
		}
	}
	if changed {
		if e := st.Write("browser-tasks", m.db); e != nil {
			return nil, e
		}
	}
	return m, nil
}
func Validate(d Definition) error {
	if !store.ValidID(d.ID) || len(d.ID) > 64 || !store.ValidID(d.Session) || strings.HasPrefix(d.Session, "task-") {
		return errors.New("valid task ID and registered parent workspace are required")
	}
	if strings.TrimSpace(d.Title) == "" || len(d.Title) > 160 || len(d.URL) > 4096 {
		return errors.New("task title or URL outside limits")
	}
	if e := browser.ValidURL(d.URL); e != nil {
		return e
	}
	if len(d.Checks) > 16 {
		return errors.New("at most 16 verification checks")
	}
	for _, c := range d.Checks {
		if len(c.Expected) > 2048 || len(c.Target) > 1024 {
			return errors.New("verification value exceeds limit")
		}
		switch c.Kind {
		case "url", "title":
			if c.Expected == "" {
				return errors.New("expected value required")
			}
		case "text":
			if c.Target == "" || c.Expected == "" {
				return errors.New("target and expected text required")
			}
		case "visible", "image-ready":
			if c.Target == "" {
				return errors.New("target required")
			}
		case "artifact":
			if !store.ValidID(c.ArtifactID) {
				return errors.New("artifact ID required")
			}
		default:
			return errors.New("unknown verification kind")
		}
	}
	return nil
}
func cloneTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	value := *t
	return &value
}

// Keep snapshots independent of the registry without a JSON round trip under
// the manager lock. New mutable Task fields must be copied here as well.
func clone(t Task) Task {
	t.Checks = slices.Clone(t.Checks)
	t.Evidence = slices.Clone(t.Evidence)
	t.History = slices.Clone(t.History)
	for i := range t.History {
		t.History[i].Evidence = slices.Clone(t.History[i].Evidence)
	}
	t.Receipts = slices.Clone(t.Receipts)
	for i := range t.Receipts {
		t.Receipts[i].Finished = cloneTime(t.Receipts[i].Finished)
	}
	t.VerifiedAt = cloneTime(t.VerifiedAt)
	return t
}
func hash(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (m *Manager) commit(t Task) error {
	next := database{Version: 1, Tasks: make(map[string]Task, len(m.db.Tasks)+1)}
	for k, v := range m.db.Tasks {
		next.Tasks[k] = v
	}
	next.Tasks[t.ID] = clone(t)
	if e := m.st.Write("browser-tasks", next); e != nil {
		return e
	}
	m.db = next
	return nil
}
func (m *Manager) Create(d Definition) (Task, bool, error) {
	if e := Validate(d); e != nil {
		return Task{}, false, e
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.db.Tasks[d.ID]; ok {
		if hash(t.Definition) != hash(d) {
			return Task{}, false, ErrConflict
		}
		return clone(t), true, nil
	}
	if archived, e := m.archived(d.ID); e == nil {
		if hash(archived.Definition) != hash(d) {
			return Task{}, false, ErrConflict
		}
		return archived, true, nil
	} else if !os.IsNotExist(e) {
		return Task{}, false, e
	}
	if len(m.db.Tasks) >= MaxTasks {
		return Task{}, false, errors.New("active task registry full; archive closed tasks explicitly; IDs are not silently evicted")
	}
	now := time.Now().UTC()
	t := Task{Definition: d, BrowserSession: "task-" + d.ID, Revision: 1, Generation: 1, State: "queued", Created: now, Updated: now, Evidence: []Evidence{}, Receipts: []Receipt{}}
	if e := m.commit(t); e != nil {
		return Task{}, false, e
	}
	return clone(t), false, nil
}
func (m *Manager) Get(id string) (Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.db.Tasks[id]
	if !ok {
		t, e := m.archived(id)
		if os.IsNotExist(e) {
			return Task{}, ErrNotFound
		}
		return t, e
	}
	return clone(t), nil
}
func (m *Manager) List(session string) []Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Task{}
	for _, t := range m.db.Tasks {
		if session == "" || t.Session == session {
			out = append(out, clone(t))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out
}

// Begin reserves one exactly identified operation before touching the browser.
// A replay returns the original record, even if the caller's revision is stale.
// Reusing an ID with changed arguments is always refused.
func (m *Manager) Begin(id string, revision uint64, requestID, action string, arguments any) (Lease, bool, error) {
	if !store.ValidID(requestID) || len(requestID) > 96 {
		return Lease{}, false, errors.New("persistent operation requestId required")
	}
	switch action {
	case "open", "call", "verify", "close":
	default:
		return Lease{}, false, errors.New("unsupported task action")
	}
	fingerprint := hash(struct {
		Action    string
		Arguments any
	}{action, arguments})
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.db.Tasks[id]
	if !ok {
		var e error
		t, e = m.archived(id)
		if e != nil {
			return Lease{}, false, ErrNotFound
		}
		for _, r := range t.Receipts {
			if r.ID == requestID && r.Fingerprint == fingerprint {
				return Lease{clone(t), requestID, fingerprint, action}, true, nil
			}
		}
		return Lease{}, false, ErrConflict
	}
	t = clone(t)
	for _, r := range t.Receipts {
		if r.ID == requestID {
			if r.Fingerprint != fingerprint {
				return Lease{}, false, ErrConflict
			}
			return Lease{clone(t), requestID, fingerprint, action}, true, nil
		}
	}
	if revision != t.Revision {
		return Lease{}, false, ErrConflict
	}
	for _, r := range t.Receipts {
		if r.State == "pending" {
			return Lease{}, false, ErrConflict
		}
	}
	if len(t.Receipts) >= MaxReceipts {
		return Lease{}, false, errors.New("task operation limit; create a new task explicitly")
	}
	switch action {
	case "open":
		if t.State != "queued" {
			return Lease{}, false, ErrConflict
		}
	case "close":
		if t.State == "closed" {
			return Lease{}, false, ErrConflict
		}
	default:
		if t.State != "active" && t.State != "verified" && t.State != "needs_review" {
			return Lease{}, false, ErrConflict
		}
	}
	if action == "verify" && len(t.Checks) == 0 {
		return Lease{}, false, errors.New("no explicit checks; execution is not proof of success")
	}
	t.Revision++
	t.Generation++
	t.Updated = time.Now().UTC()
	t.VerifiedAt = nil
	t.Evidence = []Evidence{}
	t.State = map[string]string{"open": "opening", "call": "running", "verify": "verifying", "close": "closing"}[action]
	t.Receipts = append(t.Receipts, Receipt{ID: requestID, Fingerprint: fingerprint, Action: action, State: "pending", Started: t.Updated})
	if e := m.commit(t); e != nil {
		return Lease{}, false, e
	}
	return Lease{clone(t), requestID, fingerprint, action}, false, nil
}
func (m *Manager) Finish(l Lease, o Outcome) (Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.db.Tasks[l.Task.ID]
	if !ok {
		return Task{}, ErrNotFound
	}
	t = clone(t)
	if t.Revision != l.Task.Revision {
		return clone(t), ErrConflict
	}
	i := -1
	for n, r := range t.Receipts {
		if r.ID == l.RequestID && r.Fingerprint == l.Fingerprint {
			i = n
			break
		}
	}
	if i < 0 || t.Receipts[i].State != "pending" {
		return Task{}, ErrConflict
	}
	now := time.Now().UTC()
	t.Updated = now
	t.Revision++
	t.Receipts[i].Finished = &now
	t.Receipts[i].State = "completed"
	t.State = "active"
	if o.Tab != "" {
		t.Tab = o.Tab
	}
	if o.Err != nil {
		t.State = "needs_review"
		t.Receipts[i].State = "unconfirmed"
		t.Receipts[i].Error = truncate(o.Err.Error(), 600)
		if l.Action == "open" || l.Action == "close" {
			t.State = "interrupted"
		}
	} else if l.Action == "close" {
		t.State = "closed"
		t.Tab = ""
	} else if l.Action == "verify" {
		if len(o.Evidence) != len(t.Checks) {
			return Task{}, errors.New("verification must account for every configured check")
		}
		passed := true
		for j, e := range o.Evidence {
			if hash(e.Check) != hash(t.Checks[j]) || e.Generation != t.Generation || e.At.IsZero() {
				return Task{}, errors.New("evidence does not match this task generation")
			}
			if !e.Passed {
				passed = false
			}
		}
		t.Evidence = append([]Evidence{}, o.Evidence...)
		t.History = append(t.History, Verification{At: now, Generation: t.Generation, Evidence: append([]Evidence{}, o.Evidence...)})
		if len(t.History) > 16 {
			t.History = t.History[len(t.History)-16:]
		}
		if passed {
			t.State = "verified"
			t.VerifiedAt = &now
		} else {
			t.State = "needs_review"
			t.Receipts[i].State = "failed"
		}
	}
	if e := m.commit(t); e != nil {
		return Task{}, e
	}
	return clone(t), nil
}

// Invalidate revokes evidence and pending operation leases at a human boundary.
// The browser cancellation must happen before calling this method.
func (m *Manager) Invalidate(id, reason string) (Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.db.Tasks[id]
	if !ok {
		return Task{}, ErrNotFound
	}
	t = clone(t)
	if t.State == "closed" {
		return clone(t), nil
	}
	for i := range t.Receipts {
		if t.Receipts[i].State == "pending" {
			t.Receipts[i].State = "unconfirmed"
			t.Receipts[i].Error = truncate(reason, 600)
		}
	}
	t.Revision++
	t.Generation++
	t.Updated = time.Now().UTC()
	t.VerifiedAt = nil
	t.Evidence = []Evidence{}
	if t.State != "queued" && t.State != "interrupted" {
		t.State = "needs_review"
	}
	if e := m.commit(t); e != nil {
		return Task{}, e
	}
	return clone(t), nil
}
func (m *Manager) Receipt(t Task, id string) (Receipt, error) {
	for _, r := range t.Receipts {
		if r.ID == id {
			return r, nil
		}
	}
	return Receipt{}, ErrNotFound
}
func truncate(s string, n int) string {
	if len(s) > n {
		s = s[:n] + "…"
	}
	if !utf8.ValidString(s) {
		// Match the old JSON clone's one replacement per invalid byte.
		return string([]rune(s))
	}
	return s
}
