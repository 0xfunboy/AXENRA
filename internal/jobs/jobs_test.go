package jobs

import (
	"axenra.local/app/internal/store"
	"axenra.local/app/internal/workspace"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestJobExitAndIdempotency(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses POSIX shell")
	}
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
	w, _ := workspace.Open(t.TempDir())
	spec := Spec{ID: "job", Session: "work", Program: "sh", Args: []string{"-c", "echo once >> count; exit 7"}, Seconds: 5}
	j, e := m.Start(w, spec)
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 100; i++ {
		j, _ = m.Get(j.ID)
		if j.State != "running" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if j.State != "failed" || j.Result.ExitCode != 7 {
		t.Fatal(j)
	}
	m.Start(w, spec)
	b, _ := os.ReadFile(filepath.Join(w.Root, "count"))
	if string(b) != "once\n" {
		t.Fatal(string(b))
	}
	spec.Args = []string{"-c", "true"}
	if _, e = m.Start(w, spec); e == nil {
		t.Fatal("ID conflict")
	}
}
func TestRestartNeverReplaysJob(t *testing.T) {
	st, e := store.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer st.Close()
	st.Write("process-jobs", map[string]Job{"uncertain": {Spec: Spec{ID: "uncertain"}, State: "running"}})
	m, e := New(st)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	j, _ := m.Get("uncertain")
	if j.State != "unconfirmed" {
		t.Fatal(j)
	}
}
