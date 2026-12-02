package chat

import (
	"axenra.local/app/internal/store"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type Manager struct {
	st                 *store.Store
	driver             Driver
	mu                 sync.Mutex
	chats              map[string]Binding
	requests           map[string]Record
	running            map[string]context.CancelFunc
	targets            map[string]*sync.Mutex
	ctx                context.Context
	cancel             context.CancelFunc
	wg                 sync.WaitGroup
	closed             bool
	Poll               time.Duration
	ObserveTimeout     time.Duration
	ResolveAttachments func(Binding, []string) ([]string, error)
}

func New(st *store.Store, driver Driver) (*Manager, error) {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{st: st, driver: driver, chats: map[string]Binding{}, requests: map[string]Record{}, running: map[string]context.CancelFunc{}, targets: map[string]*sync.Mutex{}, ctx: ctx, cancel: cancel, Poll: time.Second, ObserveTimeout: 30 * time.Minute}
	if e := st.Read("chat-bindings", &m.chats); e != nil && !os.IsNotExist(e) {
		cancel()
		return nil, e
	}
	if m.chats == nil {
		m.chats = map[string]Binding{}
	}
	files, e := os.ReadDir(st.Root)
	if e != nil {
		cancel()
		return nil, e
	}
	for _, f := range files {
		if !strings.HasPrefix(f.Name(), "chat-request-") || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		if len(m.requests) >= 20000 {
			cancel()
			return nil, errors.New("request ledger budget reached; archive explicitly, preserve tombstones")
		}
		var r Record
		if e = st.Read(strings.TrimSuffix(f.Name(), ".json"), &r); e != nil {
			cancel()
			return nil, e
		}
		if !r.Terminal() {
			switch r.State {
			case "queued", "preparing":
				r.State = "not_sent"
				r.Error = "Controller restarted before dispatch; explicit new user request required"
			default:
				r.State = "unconfirmed"
				r.Error = "Controller restarted across dispatch/observation; do not automatically resend"
			}
			r.Updated = time.Now().UTC()
			if e = st.Write("chat-request-"+r.ID, r); e != nil {
				cancel()
				return nil, e
			}
		}
		m.requests[r.ID] = r
	}
	return m, nil
}
func (m *Manager) target(id string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.targets[id]
	if l == nil {
		l = &sync.Mutex{}
		m.targets[id] = l
	}
	return l
}
func (m *Manager) List() []Binding {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Binding{}
	for _, b := range m.chats {
		b.AdditionalSessions = append([]string(nil), b.AdditionalSessions...)
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		return out[i].Updated.After(out[j].Updated)
	})
	return out
}
func (m *Manager) Get(id string) (Binding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.chats[id]
	if !ok {
		return b, ErrNotFound
	}
	b.AdditionalSessions = append([]string(nil), b.AdditionalSessions...)
	return b, nil
}
func (m *Manager) Put(b Binding, expected uint64) (Binding, error) {
	b.AdditionalSessions = append([]string(nil), b.AdditionalSessions...)
	if b.ID == "" {
		b.ID = store.ID()
	}
	if b.Account == "" {
		b.Account = "default"
	}
	if b.URL == "" {
		b.URL = "https://chatgpt.com/"
	}
	if e := b.Validate(); e != nil {
		return b, e
	}
	l := m.target(b.ID)
	l.Lock()
	defer l.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return b, errors.New("controller closed")
	}
	old, exists := m.chats[b.ID]
	if exists {
		if old.Revision != expected {
			return b, ErrConflict
		}
		for _, r := range m.requests {
			if r.ChatID == b.ID && (!r.Terminal() || r.State == "unconfirmed") {
				return b, errors.New("cannot rebind an admitted or running request")
			}
		}
		b.Created = old.Created
		b.Epoch = old.Epoch + 1
		b.Revision = old.Revision + 1
	} else {
		if expected != 0 {
			return b, ErrConflict
		}
		b.Created = time.Now().UTC()
		b.Epoch = 1
		b.Revision = 1
	}
	// One authority for an existing conversation in an account, never duplicate bindings.
	if b.URL != "https://chatgpt.com/" {
		for id, v := range m.chats {
			if id != b.ID && v.Account == b.Account && v.URL == b.URL {
				return b, errors.New("conversation already bound")
			}
		}
	}
	b.Updated = time.Now().UTC()
	m.chats[b.ID] = b
	if e := m.st.Write("chat-bindings", m.chats); e != nil {
		if exists {
			m.chats[b.ID] = old
		} else {
			delete(m.chats, b.ID)
		}
		return b, e
	}
	return b, nil
}
func (m *Manager) Delete(id string, expected uint64) error {
	l := m.target(id)
	l.Lock()
	defer l.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.chats[id]
	if !ok {
		return ErrNotFound
	}
	if b.Revision != expected {
		return ErrConflict
	}
	for _, r := range m.requests {
		if r.ChatID == id && (!r.Terminal() || r.State == "unconfirmed") {
			return errors.New("stop or resolve outstanding requests before deletion")
		}
	}
	delete(m.chats, id)
	if e := m.st.Write("chat-bindings", m.chats); e != nil {
		m.chats[id] = b
		return e
	}
	return nil
}
func (m *Manager) Pause(id string, paused bool) (Binding, error) {
	// Revoke immediately. Never wait behind a blocked browser operation to cancel it.
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.chats[id]
	if !ok {
		return b, ErrNotFound
	}
	old := b
	b.Paused = paused
	b.Epoch++
	b.Updated = time.Now().UTC()
	m.chats[id] = b
	if e := m.st.Write("chat-bindings", m.chats); e != nil {
		m.chats[id] = old
		return old, e
	}
	if paused {
		for rid, cancel := range m.running {
			if m.requests[rid].ChatID == id {
				cancel()
			}
		}
	}
	_, _ = m.st.Append(b.Session, "chat.control", map[string]any{"chatId": id, "paused": paused, "epoch": b.Epoch})
	return b, nil
}
func (m *Manager) Ensure(ctx context.Context, id string) (Readiness, error) {
	b, e := m.Get(id)
	if e != nil {
		return Readiness{}, e
	}
	l := m.target(id)
	l.Lock()
	defer l.Unlock()
	p, e := m.driver.Ensure(ctx, b)
	r := Readiness{Controller: true, Browser: e == nil, Login: !p.LoginRequired && !p.Challenge && p.Ready, Composer: p.Ready, Busy: p.Busy, Draft: p.Draft != "", Paused: b.Paused, Connector: "not_verified"}
	if e != nil {
		r.Reason = e.Error()
		return r, e
	}
	switch {
	case p.Challenge:
		r.Reason = "manual_verification_required"
	case p.LoginRequired:
		r.Reason = "needs_login"
	case !p.Ready:
		r.Reason = "composer_unavailable"
	case b.Paused:
		r.Reason = "human_control"
	case p.PageError != "":
		r.Reason = "native_page_error: " + p.PageError
	case p.NativeApproval:
		r.Reason = "native_approval_required"
	case p.Uploading:
		r.Reason = "attachments_uploading"
	case p.Busy:
		r.Reason = "turn_running"
	case p.Draft != "":
		r.Reason = "draft_present"
	default:
		r.Ready = true
	}
	return r, nil
}
func inputDigest(i Input) string {
	b, _ := json.Marshal(i)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (m *Manager) Submit(i Input) (Record, bool, error) {
	i.Attachments = append([]string(nil), i.Attachments...)
	if e := i.Validate(); e != nil {
		return Record{}, false, e
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return Record{}, false, errors.New("controller closed")
	}
	d := inputDigest(i)
	if old, ok := m.requests[i.ID]; ok {
		if old.Digest != d {
			return old, true, ErrConflict
		}
		return old, true, nil
	}
	b, ok := m.chats[i.ChatID]
	if !ok {
		return Record{}, false, ErrNotFound
	}
	if b.Revision != i.Revision {
		return Record{}, false, ErrConflict
	}
	if b.Paused {
		return Record{}, false, ErrPaused
	}
	if len(m.requests) >= 20000 {
		return Record{}, false, errors.New("ledger full; preserves deduplication instead of discarding IDs")
	}
	n := 0
	for _, r := range m.requests {
		if r.ChatID == i.ChatID && r.State == "unconfirmed" {
			return Record{}, false, errors.New("uncertain delivery blocks new dispatch; reconcile or explicitly dismiss it first")
		}
		if r.ChatID == i.ChatID && !r.Terminal() {
			n++
		}
	}
	if n >= 32 {
		return Record{}, false, errors.New("chat outbox full")
	}
	r := Record{Input: i, Digest: d, State: "queued", Binding: b, Epoch: b.Epoch, Created: time.Now().UTC(), Updated: time.Now().UTC()}
	if e := m.st.Write("chat-request-"+i.ID, r); e != nil {
		return r, false, e
	}
	m.requests[i.ID] = r
	m.wg.Add(1)
	go m.dispatch(i.ID)
	return r, false, nil
}
func (m *Manager) Request(id string) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.requests[id]
	if !ok {
		return r, ErrNotFound
	}
	return r, nil
}
func (m *Manager) Requests(chatID string) []Record {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Record{}
	for _, r := range m.requests {
		if chatID == "" || r.ChatID == chatID {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}
func (m *Manager) patch(id string, fn func(*Record)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.requests[id]
	if !ok {
		return ErrNotFound
	}
	fn(&r)
	r.Updated = time.Now().UTC()
	if e := m.st.Write("chat-request-"+id, r); e != nil {
		return e
	}
	m.requests[id] = r
	_, _ = m.st.Append(r.Binding.Session, "chat.request", map[string]any{"id": r.ID, "chatId": r.ChatID, "state": r.State, "error": r.Error})
	return nil
}
func (m *Manager) fail(id, state string, e error) {
	_ = m.patch(id, func(r *Record) {
		if r.Terminal() {
			return
		}
		r.State = state
		if e != nil {
			r.Error = e.Error()
		}
	})
}
func (m *Manager) eligible(r Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.chats[r.ChatID]
	if !ok {
		return ErrNotFound
	}
	if b.Paused || b.Epoch != r.Epoch {
		return ErrPaused
	}
	if b.Revision != r.Revision {
		return ErrConflict
	}
	return nil
}
func (m *Manager) dispatch(id string) {
	defer m.wg.Done()
	r, _ := m.Request(id)
	// FIFO across cooperating submitters; no future goroutine may overtake an earlier request.
	for {
		earlier := false
		m.mu.Lock()
		for _, q := range m.requests {
			if q.ChatID == r.ChatID && q.ID != id && (!q.Terminal() || q.State == "unconfirmed") && (q.Created.Before(r.Created) || (q.Created.Equal(r.Created) && q.ID < r.ID)) {
				earlier = true
				break
			}
		}
		m.mu.Unlock()
		if !earlier {
			break
		}
		if e := m.eligible(r); e != nil {
			m.fail(id, "not_sent", e)
			return
		}
		for _, q := range m.Requests(r.ChatID) {
			if q.State == "unconfirmed" {
				m.fail(id, "not_sent", errors.New("earlier request delivery is uncertain; no automatic dispatch"))
				return
			}
		}
		select {
		case <-m.ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
	if e := m.eligible(r); e != nil {
		m.fail(id, "not_sent", e)
		return
	}
	ctx, cancel := context.WithTimeout(m.ctx, m.ObserveTimeout)
	defer cancel()
	m.mu.Lock()
	m.running[id] = cancel
	m.mu.Unlock()
	defer func() { m.mu.Lock(); delete(m.running, id); m.mu.Unlock() }()
	if e := m.patch(id, func(r *Record) { r.State = "preparing" }); e != nil {
		return
	}
	l := m.target(r.ChatID)
	l.Lock()
	if e := m.eligible(r); e != nil {
		l.Unlock()
		m.fail(id, "not_sent", e)
		return
	}
	before, e := m.driver.Ensure(ctx, r.Binding)
	if e != nil {
		l.Unlock()
		m.fail(id, "not_sent", e)
		return
	}
	if !before.Ready || before.LoginRequired || before.Challenge || before.Busy || before.Draft != "" || before.NativeApproval || before.Uploading || before.PageError != "" {
		l.Unlock()
		m.fail(id, "not_sent", errors.New("chat is not ready, has a draft, needs login or has a running turn"))
		return
	}
	files := []string{}
	if len(r.Attachments) > 0 {
		if m.ResolveAttachments == nil {
			l.Unlock()
			m.fail(id, "not_sent", errors.New("attachment registry unavailable"))
			return
		}
		files, e = m.ResolveAttachments(r.Binding, r.Attachments)
		if e != nil {
			l.Unlock()
			m.fail(id, "not_sent", e)
			return
		}
	}
	if e = m.eligible(r); e != nil {
		l.Unlock()
		m.fail(id, "not_sent", e)
		return
	}
	if e = m.patch(id, func(r *Record) { r.State = "sending"; r.Before = before }); e != nil {
		l.Unlock()
		return
	}
	delivery, e := m.driver.Send(ctx, r.Binding, r.Text, files)
	l.Unlock()
	if e != nil {
		state := "not_sent"
		if delivery.MayHaveSent {
			state = "unconfirmed"
		}
		m.fail(id, state, e)
		return
	}
	if e = m.patch(id, func(r *Record) { r.State = "dispatched"; r.Before = delivery.Before }); e != nil {
		return
	}
	if e = m.monitor(ctx, id); e != nil {
		m.fail(id, "unconfirmed", e)
	}
}
func (m *Manager) monitor(ctx context.Context, id string) error {
	ticker := time.NewTicker(m.Poll)
	defer ticker.Stop()
	stable := 0
	lastFingerprint := ""
	delivered := false
	for {
		r, e := m.Request(id)
		if e != nil {
			return e
		}
		if r.Terminal() {
			return nil
		}
		p, e := m.driver.Observe(ctx, r.Binding)
		if e != nil {
			return e
		}
		if (p.UserCount > r.Before.UserCount || (p.LastUserID != "" && p.LastUserID != r.Before.LastUserID)) && strings.TrimSpace(p.LastUser) == strings.TrimSpace(r.Text) {
			delivered = true
		}
		// Existing turns, partial text and a missing Stop button alone are not completion proof.
		newerAssistant := p.AssistantCount > r.Before.AssistantCount || (p.LastAssistantID != "" && p.LastAssistantID != r.Before.LastAssistantID)
		fp := p.LastAssistantID + "\x00" + p.LastAssistant
		if delivered && newerAssistant && !p.Busy && p.Ready && p.LastAssistant != "" && p.TerminalEvidence != "" && p.PageError == "" && !p.NativeApproval {
			if fp == lastFingerprint {
				stable++
			} else {
				stable = 1
			}
			lastFingerprint = fp
		} else {
			stable = 0
		}
		e = m.patch(id, func(r *Record) {
			if r.Terminal() {
				return
			}
			r.Last = p
			if ValidConversation(p.URL) && p.URL != "https://chatgpt.com/" {
				r.Binding.URL = p.URL
			}
			if delivered && r.State == "dispatched" {
				r.State = "delivered"
			}
			if p.NativeApproval && delivered {
				r.State = "waiting_native_approval"
			}
			if p.Busy && delivered && !p.NativeApproval {
				r.State = "running"
				r.SawBusy = true
			}
			if p.LastAssistantID != "" && newerAssistant {
				r.TurnID = p.LastAssistantID
			}
			if stable >= 3 {
				r.State = "completed"
			}
		})
		if e != nil {
			return e
		}
		if ValidConversation(p.URL) && p.URL != "https://chatgpt.com/" {
			m.mu.Lock()
			b := m.chats[r.ChatID]
			if b.URL != p.URL {
				old := b
				b.URL = p.URL
				b.Updated = time.Now().UTC()
				m.chats[b.ID] = b
				if pe := m.st.Write("chat-bindings", m.chats); pe != nil {
					m.chats[b.ID] = old
				}
			}
			m.mu.Unlock()
		}
		if stable >= 3 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("observation interrupted; no automatic resend: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}
func (m *Manager) Reconcile(ctx context.Context, id string) (Record, error) {
	l := m.target("reconcile-" + id)
	l.Lock()
	defer l.Unlock()
	r, e := m.Request(id)
	if e != nil {
		return r, e
	}
	if r.State != "unconfirmed" {
		return r, errors.New("only uncertain requests can be reconciled")
	}
	p, e := m.driver.Observe(ctx, r.Binding)
	if e != nil {
		return r, e
	}
	if !(p.UserCount > r.Before.UserCount || (p.LastUserID != "" && p.LastUserID != r.Before.LastUserID)) || strings.TrimSpace(p.LastUser) != strings.TrimSpace(r.Text) {
		return r, errors.New("delivery cannot be proven; nothing resent")
	}
	e = m.patch(id, func(r *Record) { r.State = "delivered"; r.Last = p; r.Error = "" })
	if e != nil {
		return r, e
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return r, errors.New("controller closed")
	}
	ctx, cancel := context.WithTimeout(m.ctx, m.ObserveTimeout)
	m.running[id] = cancel
	m.wg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		defer cancel()
		defer func() { m.mu.Lock(); delete(m.running, id); m.mu.Unlock() }()
		if e := m.monitor(ctx, id); e != nil {
			m.fail(id, "unconfirmed", e)
		}
	}()
	return m.Request(id)
}
func (m *Manager) Stop(ctx context.Context, id, turn string) error {
	r, e := m.Request(id)
	if e != nil {
		return e
	}
	if r.Terminal() {
		return errors.New("request has no active observed turn")
	}
	if turn == "" || r.TurnID != turn {
		return errors.New("exact observed turn ID required")
	}
	l := m.target(r.ChatID)
	l.Lock()
	defer l.Unlock()
	p, e := m.driver.Observe(ctx, r.Binding)
	if e != nil {
		return e
	}
	if p.LastAssistantID != turn || !p.Busy {
		return errors.New("turn changed or is not running; stop refused")
	}
	if e = m.driver.Stop(ctx, r.Binding, p); e != nil {
		return e
	}
	return m.patch(id, func(r *Record) {
		r.State = "interrupted"
		r.Error = "Stop dispatched to exact observed turn; remote jobs must be checked separately"
	})
}
func (m *Manager) Focus(ctx context.Context, id string) error {
	b, e := m.Get(id)
	if e != nil {
		return e
	}
	return m.driver.Focus(ctx, b)
}
func (m *Manager) Screenshot(ctx context.Context, id string) (map[string]any, error) {
	b, e := m.Get(id)
	if e != nil {
		return nil, e
	}
	return m.driver.Screenshot(ctx, b)
}
func (m *Manager) HumanInput(ctx context.Context, id string, a map[string]any) error {
	if _, e := m.Pause(id, true); e != nil {
		return e
	}
	b, e := m.Get(id)
	if e != nil {
		return e
	}
	l := m.target(id)
	l.Lock()
	defer l.Unlock()
	return m.driver.Input(ctx, b, a)
}
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	m.cancel()
	m.mu.Unlock()
	m.wg.Wait()
	_ = m.driver.Close()
}

// Dismiss records an owner's explicit decision to abandon an uncertain request.
// It never claims task success and never sends or stops anything.
func (m *Manager) Dismiss(ctx context.Context, id, reason string) (Record, error) {
	if len(strings.TrimSpace(reason)) < 8 || len(reason) > 1000 {
		return Record{}, errors.New("explicit inspection reason (8..1000 bytes) required")
	}
	r, e := m.Request(id)
	if e != nil {
		return r, e
	}
	if r.State != "unconfirmed" {
		return r, errors.New("only uncertain requests can be dismissed")
	}
	l := m.target(r.ChatID)
	l.Lock()
	defer l.Unlock()
	p, e := m.driver.Observe(ctx, r.Binding)
	if e != nil {
		return r, e
	}
	if p.Busy || !p.Ready {
		return r, errors.New("inspect the native chat and wait for it to be idle first")
	}
	e = m.patch(id, func(v *Record) {
		if v.State == "unconfirmed" {
			v.State = "cancelled"
			v.Error = "Owner dismissed uncertainty after inspection: " + reason
			v.Last = p
		}
	})
	if e != nil {
		return r, e
	}
	return m.Request(id)
}
