package atp

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"axenra.local/app/internal/store"
)

func TestPlanAdmissionUsesChatAndDoesNotInventTaskCompletion(t *testing.T) {
	st, e := store.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer st.Close()
	m, e := New(st)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	m.Load = func(o RunOptions) (Plan, error) {
		return Plan{Name: "review", Nodes: []Node{{ID: "one", Status: "READY"}}}, nil
	}
	submits := 0
	m.Submit = func(_ context.Context, chat, id, text string) (string, error) {
		submits++
		if chat != "chat-one" || text == "" {
			t.Fatal(chat, text)
		}
		return id, nil
	}
	state := "running"
	m.Outcome = func(string) (string, error) { return state, nil }
	opts := RunOptions{Session: "work", ChatID: "chat-one", Plan: "/review.atp.json"}
	r, e := m.Start(opts)
	if e != nil || r.Phase != "admitted" {
		t.Fatal(r, e)
	}
	if _, e = m.Start(opts); e == nil || submits != 1 {
		t.Fatal("duplicate active plan", e, submits)
	}
	if m.List()[0].Phase != "admitted" {
		t.Fatal("inferred finish")
	}
	state = "completed"
	if m.List()[0].Phase != "response_completed" {
		t.Fatal("reply is not plan completion")
	}
	opts.CommitPerNode = true
	if _, e = m.Start(opts); e == nil || submits != 1 {
		t.Fatal("automatic commit enabled")
	}
}

func TestPlanRestartPreservesAdmissionUncertaintyAndRejectsCorruption(t *testing.T) {
	root := t.TempDir()
	st, e := store.Open(root)
	if e != nil {
		t.Fatal(e)
	}
	pending := map[string]Run{"r": {ID: "r", Session: "w", Plan: "p", Phase: "submitting", RequestID: "original"}}
	if e = st.Write("atp-runs", pending); e != nil {
		t.Fatal(e)
	}
	m, e := New(st)
	if e != nil {
		t.Fatal(e)
	}
	r := m.List()[0]
	if r.Phase != "unconfirmed" || r.RequestID != "original" {
		t.Fatal(r)
	}
	m.Close()
	st.Close()
	if e = os.WriteFile(filepath.Join(root, "atp-runs.json"), []byte("invalid"), 0600); e != nil {
		t.Fatal(e)
	}
	st, e = store.Open(root)
	if e != nil {
		t.Fatal(e)
	}
	defer st.Close()
	if _, e = New(st); e == nil {
		t.Fatal("corrupt admission history replaced with empty runs")
	}
}
