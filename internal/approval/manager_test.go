package approval

import (
	"axenra.local/app/internal/store"
	"context"
	"testing"
	"time"
)

func waiting(t *testing.T, m *Manager) Approval {
	t.Helper()
	for i := 0; i < 100; i++ {
		a := m.Approvals()
		if len(a) > 0 {
			return a[0]
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no pending approval")
	return Approval{}
}
func TestApprovalSingleUseAndSnapshotIsolation(t *testing.T) {
	st, _ := store.Open(t.TempDir())
	defer st.Close()
	m := NewManager(st)
	defer m.Close()
	done := make(chan error, 1)
	go func() {
		done <- m.Ask(context.Background(), "r", "work", "write", map[string]any{"nested": map[string]any{"x": "reviewed"}})
	}()
	a := waiting(t, m)
	a.Arguments["nested"].(map[string]any)["x"] = "tampered"
	if m.Approvals()[0].Arguments["nested"].(map[string]any)["x"] != "reviewed" {
		t.Fatal("mutable snapshot")
	}
	if e := m.Approve(a.ID, true); e != nil {
		t.Fatal(e)
	}
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if m.Approve(a.ID, true) == nil {
		t.Fatal("replayed approval")
	}
}
func TestCancellationAndCloseDeny(t *testing.T) {
	for _, closeAll := range []bool{false, true} {
		st, _ := store.Open(t.TempDir())
		m := NewManager(st)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- m.Ask(ctx, "r", "work", "write", nil) }()
		waiting(t, m)
		if closeAll {
			m.Close()
		} else {
			cancel()
		}
		if e := <-done; e == nil {
			t.Fatal("cancelled permission accepted")
		}
		cancel()
		m.Close()
		st.Close()
	}
}
