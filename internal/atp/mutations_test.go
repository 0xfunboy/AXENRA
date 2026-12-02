package atp

import (
	"axenra.local/app/internal/store"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "work.atp.json")
	err := os.WriteFile(path, []byte(`{"meta":{"project_status":"DRAFT","custom":"preserved"},"nodes":{"first":{"status":"READY","instruction":"inspect","dependencies":[]},"next":{"status":"LOCKED","dependencies":["first"]}}}`), 0755)
	if err != nil {
		t.Fatal(err)
	}
	return root, path
}
func invoke(t *testing.T, root, path, cmd string, args ...string) graph {
	t.Helper()
	s, e := (Librarian{}).Call(context.Background(), root, path, cmd, args)
	if e != nil {
		t.Fatal(cmd, e)
	}
	var g graph
	if json.Unmarshal([]byte(s), &g) != nil {
		t.Fatal(s)
	}
	return g
}
func TestNativePlanLifecycle(t *testing.T) {
	root, path := fixture(t)
	if _, e := (Librarian{}).Call(context.Background(), root, path, "atp-claim-task", []string{"--agent-id", "a"}); e == nil {
		t.Fatal("claimed draft")
	}
	invoke(t, root, path, "atp-activate-project", "--actor-id", "owner", "--reason", "reviewed")
	g := invoke(t, root, path, "atp-claim-task", "--agent-id", "a")
	n := obj(obj(g["nodes"])["first"])
	if n["worker_id"] != "a" {
		t.Fatal(n)
	}
	if _, e := (Librarian{}).Call(context.Background(), root, path, "atp-release-claim", []string{"--node-id", "first", "--agent-id", "other", "--reason", "x"}); e == nil {
		t.Fatal("claim stolen")
	}
	g = invoke(t, root, path, "atp-complete-task", "--node-id", "first", "--agent-id", "a", "--report", "verified", "--artifact", "proof.txt")
	ns := obj(g["nodes"])
	if obj(ns["next"])["status"] != "READY" || obj(ns["first"])["worker_id"] != nil {
		t.Fatal(ns)
	}
	if metadata(g)["custom"] != "preserved" || !strings.HasPrefix(str(metadata(g)["graph_version"]), "g1:") {
		t.Fatal(g)
	}
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0755 {
		t.Fatal("permissions lost")
	}
}
func TestFuturePatchOptimisticAndAtomic(t *testing.T) {
	root, path := fixture(t)
	g := invoke(t, root, path, "atp-read-graph")
	version := str(metadata(g)["graph_version"])
	patch := filepath.Join(root, "patch.json")
	os.WriteFile(patch, []byte(`{"rewire_edges":[{"id":"first","dependencies":["next"]}]}`), 0600)
	before, _ := os.ReadFile(path)
	_, e := (Librarian{}).Call(context.Background(), root, path, "atp-apply-future-patch", []string{"--expected-graph-version", version, "--patch-file", patch, "--actor-id", "owner", "--reason", "cycle"})
	if e == nil {
		t.Fatal("cycle accepted")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("partial write")
	}
	os.WriteFile(patch, []byte(`{"update_nodes":[{"id":"next","title":"Reviewed future work"}]}`), 0600)
	invoke(t, root, path, "atp-apply-future-patch", "--expected-graph-version", version, "--patch-file", patch, "--actor-id", "owner", "--reason", "reviewed")
	if _, e = (Librarian{}).Call(context.Background(), root, path, "atp-apply-future-patch", []string{"--expected-graph-version", version, "--patch-file", patch, "--actor-id", "owner", "--reason", "stale"}); e == nil {
		t.Fatal("stale version accepted")
	}
}
func TestNativeDecompositionClosesScope(t *testing.T) {
	root, path := fixture(t)
	invoke(t, root, path, "atp-activate-project", "--actor-id", "owner", "--reason", "reviewed")
	sub := filepath.Join(root, "children.json")
	os.WriteFile(sub, []byte(`[{"id":"child-a","instruction":"test","dependencies":[]},{"id":"child-b","instruction":"verify","dependencies":["child-a"]}]`), 0600)
	invoke(t, root, path, "atp-decompose-task", "--parent-id", "first", "--subtasks-file", sub)
	for _, id := range []string{"child-a", "child-b"} {
		invoke(t, root, path, "atp-claim-task", "--node-id", id, "--agent-id", "worker")
		invoke(t, root, path, "atp-complete-task", "--node-id", id, "--report", "test evidence", "--status", "DONE")
	}
	g := invoke(t, root, path, "atp-read-graph")
	ns := obj(g["nodes"])
	if obj(ns["first"])["status"] != "COMPLETED" || obj(ns["next"])["status"] != "READY" {
		t.Fatal(ns)
	}
}
func TestNativePlanCrossProcessLock(t *testing.T) {
	root, path := fixture(t)
	lock, e := store.LockDocument(path + ".axenra-lock")
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Close()
	if _, e = (Librarian{}).Call(context.Background(), root, path, "atp-read-graph", nil); e == nil {
		t.Fatal("lock bypass")
	}
}
func TestPlanRefusesInvalidEdges(t *testing.T) {
	root, path := fixture(t)
	os.WriteFile(path, []byte(`{"nodes":{"x":{"status":"READY","dependencies":["missing"]}}}`), 0600)
	if _, e := (Librarian{}).Call(context.Background(), root, path, "atp-read-graph", nil); e == nil {
		t.Fatal("invalid edge")
	}
}
