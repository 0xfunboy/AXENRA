package chat

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"axenra.local/app/internal/store"
)

type fakeDriver struct {
	mu        sync.Mutex
	p         Snapshot
	sends     int
	texts     []string
	sendErr   error
	may       bool
	immediate bool
	blocked   chan struct{}
	started   chan struct{}
	stops     int
}

func (f *fakeDriver) Ensure(ctx context.Context, b Binding) (Snapshot, error) {
	if f.started != nil {
		select {
		case f.started <- struct{}{}:
		default:
		}
	}
	if f.blocked != nil {
		select {
		case <-ctx.Done():
			return Snapshot{}, ctx.Err()
		case <-f.blocked:
		}
	}
	return f.Observe(ctx, b)
}
func (f *fakeDriver) Observe(ctx context.Context, b Binding) (Snapshot, error) {
	if e := ctx.Err(); e != nil {
		return Snapshot{}, e
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.p, nil
}
func (f *fakeDriver) Send(ctx context.Context, b Binding, text string, files []string) (Delivery, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d := Delivery{Before: f.p, MayHaveSent: f.may}
	if e := ctx.Err(); e != nil {
		return d, e
	}
	f.sends++
	f.texts = append(f.texts, text)
	if f.sendErr != nil {
		return d, f.sendErr
	}
	f.p.UserCount++
	f.p.LastUser = text
	f.p.LastUserID = fmt.Sprint("u", f.p.UserCount)
	f.p.AssistantCount++
	f.p.LastAssistantID = fmt.Sprint("a", f.p.AssistantCount)
	f.p.LastAssistant = "A reply, not proof of task success"
	f.p.Busy = !f.immediate
	f.p.TerminalEvidence = "fake-driver-explicit-terminal"
	d.MayHaveSent = true
	return d, nil
}
func (f *fakeDriver) Stop(ctx context.Context, b Binding, s Snapshot) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops++
	f.p.Busy = false
	return nil
}
func (f *fakeDriver) Focus(context.Context, Binding) error { return nil }
func (f *fakeDriver) Screenshot(context.Context, Binding) (map[string]any, error) {
	return map[string]any{"data": ""}, nil
}
func (f *fakeDriver) Input(context.Context, Binding, map[string]any) error { return nil }
func (f *fakeDriver) Close() error                                         { return nil }
func fixture(t *testing.T, f *fakeDriver) (*Manager, *store.Store, Binding) {
	t.Helper()
	st, e := store.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	m, e := New(st, f)
	if e != nil {
		t.Fatal(e)
	}
	m.Poll = time.Millisecond
	m.ObserveTimeout = 2 * time.Second
	b, e := m.Put(Binding{ID: "chat1", Session: "work", Account: "account"}, 0)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { m.Close(); st.Close() })
	return m, st, b
}
func input(b Binding, id string) Input {
	return Input{ID: id, ChatID: b.ID, Revision: b.Revision, Text: "Review this workspace"}
}
func await(t *testing.T, m *Manager, id string, pred func(Record) bool) Record {
	t.Helper()
	end := time.Now().Add(3 * time.Second)
	for time.Now().Before(end) {
		r, e := m.Request(id)
		if e == nil && pred(r) {
			return r
		}
		time.Sleep(time.Millisecond)
	}
	r, _ := m.Request(id)
	t.Fatalf("state timeout: %+v", r)
	return r
}
func TestConcurrentIdempotency(t *testing.T) {
	f := &fakeDriver{p: Snapshot{Ready: true}, immediate: true}
	m, _, b := fixture(t, f)
	var wg sync.WaitGroup
	var fresh atomic.Int32
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, replay, e := m.Submit(input(b, "same-request"))
			if e != nil {
				t.Error(e)
			}
			if !replay {
				fresh.Add(1)
			}
		}()
	}
	wg.Wait()
	await(t, m, "same-request", func(r Record) bool { return r.State == "completed" })
	f.mu.Lock()
	defer f.mu.Unlock()
	if fresh.Load() != 1 || f.sends != 1 {
		t.Fatalf("admissions %d sends %d", fresh.Load(), f.sends)
	}
}
func TestConflictingReplayRejected(t *testing.T) {
	f := &fakeDriver{p: Snapshot{Ready: true}, immediate: true}
	m, _, b := fixture(t, f)
	i := input(b, "fixed")
	m.Submit(i)
	i.Text = "different"
	if _, _, e := m.Submit(i); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
}
func TestPrepareDoesNotSend(t *testing.T) {
	f := &fakeDriver{p: Snapshot{Ready: true}}
	m, _, b := fixture(t, f)
	r, e := m.Ensure(context.Background(), b.ID)
	if e != nil || !r.Ready || f.sends != 0 {
		t.Fatal(r, e)
	}
}
func TestUnsafeComposerNeverSends(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    Snapshot
	}{{"draft", Snapshot{Ready: true, Draft: "human draft"}}, {"login", Snapshot{LoginRequired: true}}, {"challenge", Snapshot{Challenge: true}}, {"busy", Snapshot{Ready: true, Busy: true}}, {"missing", Snapshot{}}} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeDriver{p: tc.p}
			m, _, b := fixture(t, f)
			m.Submit(input(b, "guard"))
			r := await(t, m, "guard", func(r Record) bool { return r.Terminal() })
			if r.State != "not_sent" || f.sends != 0 {
				t.Fatal(r, f.sends)
			}
		})
	}
}
func TestImmediateTakeoverCancelsBlockedPreparation(t *testing.T) {
	f := &fakeDriver{p: Snapshot{Ready: true}, blocked: make(chan struct{}), started: make(chan struct{}, 1)}
	m, _, b := fixture(t, f)
	m.Submit(input(b, "paused"))
	<-f.started
	begin := time.Now()
	if _, e := m.Pause(b.ID, true); e != nil {
		t.Fatal(e)
	}
	if time.Since(begin) > 150*time.Millisecond {
		t.Fatal("takeover waited on browser")
	}
	r := await(t, m, "paused", func(r Record) bool { return r.Terminal() })
	if r.State != "not_sent" || f.sends != 0 {
		t.Fatal(r)
	}
}
func TestRequestUncertaintyNeverReplays(t *testing.T) {
	f := &fakeDriver{p: Snapshot{Ready: true}, sendErr: errors.New("lost ack"), may: true}
	m, _, b := fixture(t, f)
	i := input(b, "unknown")
	m.Submit(i)
	r := await(t, m, "unknown", func(r Record) bool { return r.Terminal() })
	if r.State != "unconfirmed" {
		t.Fatal(r)
	}
	m.Submit(i)
	if _, _, e := m.Submit(input(b, "next")); e == nil {
		t.Fatal("new dispatch despite uncertainty")
	}
	if f.sends != 1 {
		t.Fatal(f.sends)
	}
	if _, e := m.Dismiss(context.Background(), i.ID, "Native chat inspected, request deliberately abandoned"); e != nil {
		t.Fatal(e)
	}
}
func TestDurableRestartNoReplay(t *testing.T) {
	for _, state := range []string{"queued", "preparing", "sending", "dispatched", "delivered", "running", "completed"} {
		t.Run(state, func(t *testing.T) {
			st, e := store.Open(t.TempDir())
			if e != nil {
				t.Fatal(e)
			}
			defer st.Close()
			f := &fakeDriver{p: Snapshot{Ready: true}}
			b := Binding{ID: "c", Session: "w", Account: "a", Revision: 1, Epoch: 1}
			i := input(b, "restart")
			r := Record{Input: i, Digest: inputDigest(i), State: state, Binding: b}
			st.Write("chat-bindings", map[string]Binding{"c": b})
			st.Write("chat-request-restart", r)
			m, e := New(st, f)
			if e != nil {
				t.Fatal(e)
			}
			defer m.Close()
			got, _ := m.Request(i.ID)
			expected := "unconfirmed"
			if state == "queued" || state == "preparing" {
				expected = "not_sent"
			}
			if state == "completed" {
				expected = state
			}
			if got.State != expected || f.sends != 0 {
				t.Fatal(got.State)
			}
			if _, replay, e := m.Submit(i); e != nil || !replay {
				t.Fatal(e, replay)
			}
		})
	}
}
func TestExactTurnStop(t *testing.T) {
	f := &fakeDriver{p: Snapshot{Ready: true}}
	m, _, b := fixture(t, f)
	m.Submit(input(b, "turn"))
	r := await(t, m, "turn", func(r Record) bool { return r.State == "running" && r.TurnID != "" })
	if e := m.Stop(context.Background(), r.ID, "wrong-turn"); e == nil {
		t.Fatal("stopped different turn")
	}
	if e := m.Stop(context.Background(), r.ID, r.TurnID); e != nil {
		t.Fatal(e)
	}
	time.Sleep(20 * time.Millisecond)
	r, _ = m.Request(r.ID)
	if r.State != "interrupted" || f.stops != 1 {
		t.Fatal(r)
	}
}
func TestBindingRevisionAndDuplicateConversation(t *testing.T) {
	f := &fakeDriver{}
	m, _, b := fixture(t, f)
	b.URL = "https://chatgpt.com/c/abc-123"
	b, e := m.Put(b, b.Revision)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = m.Put(b, 1); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	b.ID = "other"
	if _, e = m.Put(b, 0); e == nil {
		t.Fatal("duplicate conversation accepted")
	}
	b.URL = "https://evil.example/c/abc"
	if _, e = m.Put(b, 0); e == nil {
		t.Fatal("foreign URL accepted")
	}
}
func TestFIFOQueue(t *testing.T) {
	f := &fakeDriver{p: Snapshot{Ready: true}, immediate: true}
	m, _, b := fixture(t, f)
	for n := 0; n < 8; n++ {
		i := input(b, fmt.Sprintf("q%d", n))
		i.Text = fmt.Sprintf("message %d", n)
		if _, _, e := m.Submit(i); e != nil {
			t.Fatal(e)
		}
	}
	await(t, m, "q7", func(r Record) bool { return r.State == "completed" })
	f.mu.Lock()
	defer f.mu.Unlock()
	for n, text := range f.texts {
		if text != fmt.Sprintf("message %d", n) {
			t.Fatal(f.texts)
		}
	}
}
func TestNoCompletionWithoutDeliveredUserMessage(t *testing.T) {
	f := &fakeDriver{p: Snapshot{Ready: true}, immediate: false}
	m, _, b := fixture(t, f)
	m.ObserveTimeout = 90 * time.Millisecond
	m.Submit(input(b, "incomplete"))
	await(t, m, "incomplete", func(r Record) bool { return r.State == "running" })
	f.mu.Lock()
	f.p.Busy = false
	f.p.UserCount = 0
	f.p.LastUser = "someone else"
	f.p.LastAssistant = ""
	f.mu.Unlock()
	r := await(t, m, "incomplete", func(r Record) bool { return r.Terminal() })
	if r.State != "unconfirmed" {
		t.Fatal(r)
	}
}
func TestInputsValidated(t *testing.T) {
	b := Binding{ID: "c", Revision: 1}
	for _, f := range []func(*Input){func(i *Input) { i.ID = "../bad" }, func(i *Input) { i.Text = "   " }, func(i *Input) { i.Revision = 0 }, func(i *Input) { i.Attachments = []string{"/etc/passwd"} }} {
		i := input(b, "ok")
		f(&i)
		if i.Validate() == nil {
			t.Fatal(i)
		}
	}
}
