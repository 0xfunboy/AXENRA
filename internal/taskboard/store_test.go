package taskboard

import (
	"axenra.local/app/internal/store"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func registry(t *testing.T) (*Manager, *store.Store) {
	t.Helper()
	s, e := store.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	m, e := New(s)
	if e != nil {
		t.Fatal(e)
	}
	return m, s
}
func def() Definition {
	return Definition{ID: "review", Session: "one", Title: "Review fixture", URL: "about:blank", Checks: []Check{{Kind: "title", Expected: "Fixture"}}}
}
func create(t *testing.T, m *Manager) Task {
	t.Helper()
	v, _, e := m.Create(def())
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func opened(t *testing.T, m *Manager) Task {
	t.Helper()
	v := create(t, m)
	l, _, e := m.Begin(v.ID, v.Revision, "open-one", "open", nil)
	if e != nil {
		t.Fatal(e)
	}
	v, e = m.Finish(l, Outcome{Tab: "t1"})
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func TestCreateReplayAndConflict(t *testing.T) {
	m, _ := registry(t)
	v := create(t, m)
	if v.State != "queued" || v.BrowserSession != "task-review" {
		t.Fatal(v)
	}
	w, replay, e := m.Create(def())
	if e != nil || !replay || w.Revision != v.Revision {
		t.Fatal(w, replay, e)
	}
	d := def()
	d.URL = "https://example.test/"
	if _, _, e = m.Create(d); e == nil {
		t.Fatal("conflicting definition accepted")
	}
}
func TestDefinitionValidation(t *testing.T) {
	for _, f := range []func(*Definition){func(d *Definition) { d.ID = "../x" }, func(d *Definition) { d.Session = "task-private" }, func(d *Definition) { d.Title = "" }, func(d *Definition) { d.URL = "javascript:alert(1)" }, func(d *Definition) { d.Checks = []Check{{Kind: "unknown"}} }, func(d *Definition) { d.Checks = []Check{{Kind: "text", Expected: "x"}} }, func(d *Definition) { d.Checks = make([]Check, 17) }} {
		d := def()
		f(&d)
		if Validate(d) == nil {
			t.Fatal(d)
		}
	}
}
func TestOneConcurrentOperation(t *testing.T) {
	m, _ := registry(t)
	v := create(t, m)
	var wg sync.WaitGroup
	var won atomic.Int32
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, replay, e := m.Begin(v.ID, v.Revision, store.ID(), "open", nil)
			if e == nil && !replay {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatal(won.Load())
	}
}
func TestReceiptReplayUsesOriginalID(t *testing.T) {
	m, _ := registry(t)
	v := opened(t, m)
	l, replayed, e := m.Begin(v.ID, 1, "open-one", "open", nil)
	if e != nil || !replayed || l.Task.Revision != v.Revision {
		t.Fatal(l, replayed, e)
	}
	if _, _, e = m.Begin(v.ID, v.Revision, "open-one", "open", map[string]any{"url": "different"}); e == nil {
		t.Fatal("payload substitution")
	}
}
func TestRestartNeverReplaysSideEffects(t *testing.T) {
	m, s := registry(t)
	v := create(t, m)
	_, _, e := m.Begin(v.ID, v.Revision, "request", "open", nil)
	if e != nil {
		t.Fatal(e)
	}
	r, e := New(s)
	if e != nil {
		t.Fatal(e)
	}
	v, _ = r.Get(v.ID)
	if v.State != "interrupted" || v.Receipts[0].State != "unconfirmed" {
		t.Fatal(v)
	}
	_, replayed, e := r.Begin(v.ID, 1, "request", "open", nil)
	if e != nil || !replayed {
		t.Fatal(e)
	}
	if _, _, e = r.Begin(v.ID, v.Revision, "newid", "open", nil); e == nil {
		t.Fatal("restart reran browser open")
	}
}
func TestVerificationRequiresEveryFreshCheck(t *testing.T) {
	for _, mode := range []string{"missing", "wrong-generation", "wrong-check", "zero-time", "pass", "failed"} {
		t.Run(mode, func(t *testing.T) {
			m, _ := registry(t)
			v := opened(t, m)
			l, _, e := m.Begin(v.ID, v.Revision, "verify", "verify", nil)
			if e != nil {
				t.Fatal(e)
			}
			ev := Evidence{Check: v.Checks[0], Passed: true, Generation: l.Task.Generation, At: time.Now()}
			o := Outcome{Evidence: []Evidence{ev}}
			switch mode {
			case "missing":
				o.Evidence = nil
			case "wrong-generation":
				o.Evidence[0].Generation--
			case "wrong-check":
				o.Evidence[0].Check.Expected = "different"
			case "zero-time":
				o.Evidence[0].At = time.Time{}
			case "failed":
				o.Evidence[0].Passed = false
			}
			got, e := m.Finish(l, o)
			if mode == "pass" {
				if e != nil || got.State != "verified" || got.VerifiedAt == nil || len(got.History) != 1 {
					t.Fatal(got, e)
				}
			} else if mode == "failed" {
				if e != nil || got.State != "needs_review" || got.Receipts[1].State != "failed" {
					t.Fatal(got, e)
				}
			} else {
				if e == nil {
					t.Fatal("bad proof accepted")
				}
				got, _ = m.Get(v.ID)
				if got.Receipts[1].State != "pending" {
					t.Fatal("invalid proof mutated registry")
				}
			}
		})
	}
}
func TestTakeoverInvalidatesLateFinish(t *testing.T) {
	m, _ := registry(t)
	v := opened(t, m)
	l, _, _ := m.Begin(v.ID, v.Revision, "call", "call", nil)
	v, e := m.Invalidate(v.ID, "human takeover")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = m.Finish(l, Outcome{}); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if v.Receipts[1].State != "unconfirmed" || v.VerifiedAt != nil {
		t.Fatal(v)
	}
}
func TestWriteFailureLeavesMemoryUntouched(t *testing.T) {
	m, s := registry(t)
	v := opened(t, m)
	l, _, _ := m.Begin(v.ID, v.Revision, "call", "call", nil)
	before, _ := m.Get(v.ID)
	file := filepath.Join(s.Root, "browser-tasks.json")
	if e := os.Remove(file); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(file, 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := m.Finish(l, Outcome{}); e == nil {
		t.Fatal("write unexpectedly worked")
	}
	after, _ := m.Get(v.ID)
	if hash(before) != hash(after) {
		t.Fatal("in-memory registry changed despite failed commit")
	}
}
func TestEmptyCheckDoesNotCertifyCompletion(t *testing.T) {
	m, _ := registry(t)
	d := def()
	d.Checks = nil
	v, _, _ := m.Create(d)
	l, _, _ := m.Begin(v.ID, v.Revision, "open", "open", nil)
	v, _ = m.Finish(l, Outcome{Tab: "x"})
	if _, _, e := m.Begin(v.ID, v.Revision, "verify", "verify", nil); e == nil {
		t.Fatal("zero checks verified")
	}
}
func TestDefensiveCopiesAndSessionFilter(t *testing.T) {
	m, _ := registry(t)
	v := opened(t, m)
	v.Checks[0].Expected = "mutated"
	v.Receipts[0].State = "evil"
	w, _ := m.Get(v.ID)
	if w.Checks[0].Expected != "Fixture" || w.Receipts[0].State != "completed" {
		t.Fatal(w)
	}
	if len(m.List("two")) != 0 {
		t.Fatal("cross workspace list")
	}
}
func TestRegistryAndReceiptLimitsAreHard(t *testing.T) {
	m, _ := registry(t)
	v := create(t, m)
	m.mu.Lock()
	v.Receipts = make([]Receipt, MaxReceipts)
	m.db.Tasks[v.ID] = v
	m.mu.Unlock()
	if _, _, e := m.Begin(v.ID, v.Revision, "new", "open", nil); e == nil {
		t.Fatal("silently pruned IDs")
	}
}
func TestVerificationHistorySurvivesInvalidation(t *testing.T) {
	m, s := registry(t)
	v := opened(t, m)
	l, _, _ := m.Begin(v.ID, v.Revision, "verify", "verify", nil)
	v, e := m.Finish(l, Outcome{Evidence: []Evidence{{Check: v.Checks[0], Passed: true, At: time.Now(), Generation: l.Task.Generation}}})
	if e != nil {
		t.Fatal(e)
	}
	v, e = m.Invalidate(v.ID, "human")
	if e != nil || len(v.History) != 1 || len(v.Evidence) != 0 || v.VerifiedAt != nil {
		t.Fatal(v, e)
	}
	r, e := New(s)
	if e != nil {
		t.Fatal(e)
	}
	v, _ = r.Get(v.ID)
	if len(v.History) != 1 || v.State != "interrupted" {
		t.Fatal(v)
	}
}
func TestArchivingKeepsReceiptsAndIDReservations(t *testing.T) {
	m, _ := registry(t)
	v := opened(t, m)
	l, _, _ := m.Begin(v.ID, v.Revision, "close-one", "close", nil)
	v, _ = m.Finish(l, Outcome{})
	v, e := m.Archive(v.ID, v.Revision)
	if e != nil || !v.Archived || len(m.List("one")) != 0 {
		t.Fatal(v, e)
	}
	list, e := m.Archived("one", "", 200)
	if e != nil || len(list) != 1 {
		t.Fatal(list, e)
	}
	got, e := m.Get(v.ID)
	if e != nil || len(got.Receipts) != 2 {
		t.Fatal(got, e)
	}
	_, replay, e := m.Begin(v.ID, 1, "open-one", "open", nil)
	if e != nil || !replay {
		t.Fatal("archive lost idempotency", e)
	}
	if _, _, e = m.Begin(v.ID, v.Revision, "new-id", "open", nil); e == nil {
		t.Fatal("archive reopened")
	}
	_, replay, e = m.Create(def())
	if e != nil || !replay {
		t.Fatal("archive ID reused", e)
	}
	d := def()
	d.Title = "substitution"
	if _, _, e = m.Create(d); e == nil {
		t.Fatal("archive identity overwritten")
	}
}
func TestActiveTaskCannotBeArchived(t *testing.T) {
	m, _ := registry(t)
	v := opened(t, m)
	if _, e := m.Archive(v.ID, v.Revision); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
}
