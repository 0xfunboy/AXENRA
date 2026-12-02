package atp

import (
	"axenra.local/app/internal/store"
	"axenra.local/app/internal/workspace"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type graph map[string]any

func obj(v any) map[string]any { m, _ := v.(map[string]any); return m }
func str(v any) string         { s, _ := v.(string); return s }
func list(v any) ([]string, error) {
	if v == nil {
		return []string{}, nil
	}
	a, ok := v.([]any)
	if !ok {
		return nil, errors.New("expected string array")
	}
	out := []string{}
	seen := map[string]bool{}
	for _, x := range a {
		s, ok := x.(string)
		if !ok || s == "" || seen[s] {
			return nil, errors.New("invalid or duplicate array entry")
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, nil
}
func arr(a []string) []any {
	b := make([]any, len(a))
	for i, s := range a {
		b[i] = s
	}
	return b
}
func ordered(nodes map[string]any) []string {
	a := []string{}
	for id := range nodes {
		a = append(a, id)
	}
	sort.Strings(a)
	return a
}
func closed(n map[string]any) bool {
	return n["future_state"] == "CLOSED" || n["future_state"] == "SUPERSEDED"
}
func metadata(g graph) map[string]any {
	m := obj(g["meta"])
	if m == nil {
		m = map[string]any{}
		g["meta"] = m
	}
	return m
}

// The version is deliberately namespaced. It is not the Python librarian's
// canonicalization contract and cannot silently accept an old optimistic token.
func graphVersion(g graph) string {
	m := metadata(g)
	prev, ok := m["graph_version"]
	delete(m, "graph_version")
	b, _ := json.Marshal(g)
	if ok {
		m["graph_version"] = prev
	}
	h := sha256.Sum256(b)
	return "g1:" + hex.EncodeToString(h[:8])
}
func validate(g graph) error {
	ns := obj(g["nodes"])
	if len(ns) == 0 || len(ns) > MaxNodes {
		return errors.New("plan requires 1..4096 nodes")
	}
	edges := map[string][]string{}
	for id, raw := range ns {
		n := obj(raw)
		if n == nil || id == "" || len(id) > 200 {
			return errors.New("invalid node")
		}
		if !contains([]string{"LOCKED", "READY", "CLAIMED", "COMPLETED", "FAILED"}, str(n["status"])) {
			return fmt.Errorf("invalid status: %s", id)
		}
		if n["status"] == "CLAIMED" && str(n["worker_id"]) == "" {
			return fmt.Errorf("claimed node %s needs worker_id", id)
		}
		deps, e := list(n["dependencies"])
		if e != nil {
			return fmt.Errorf("%s dependencies: %w", id, e)
		}
		for _, d := range deps {
			other := obj(ns[d])
			if other == nil || d == id {
				return fmt.Errorf("invalid edge %s -> %s", id, d)
			}
			if !closed(n) && n["status"] != "COMPLETED" && closed(other) {
				return fmt.Errorf("active node %s depends on closed %s", id, d)
			}
		}
		edges[id] = append(edges[id], deps...)
		if n["type"] == "SCOPE" {
			kids, e := list(n["scope_children"])
			if e != nil || len(kids) == 0 {
				return fmt.Errorf("invalid scope %s", id)
			}
			for _, d := range kids {
				if ns[d] == nil || d == id {
					return fmt.Errorf("invalid scope child %s", d)
				}
			}
			edges[id] = append(edges[id], kids...)
		}
	}
	state := map[string]int{}
	var visit func(string) error
	visit = func(id string) error {
		if state[id] == 1 {
			return errors.New("dependency/scope cycle")
		}
		if state[id] == 2 {
			return nil
		}
		state[id] = 1
		for _, d := range edges[id] {
			if e := visit(d); e != nil {
				return e
			}
		}
		state[id] = 2
		return nil
	}
	for id := range ns {
		if e := visit(id); e != nil {
			return e
		}
	}
	return nil
}
func refresh(g graph) {
	ns := obj(g["nodes"])
	for pass := 0; pass < len(ns); pass++ {
		changed := false
		for _, id := range ordered(ns) {
			n := obj(ns[id])
			if closed(n) {
				continue
			}
			status := str(n["status"])
			if n["type"] == "SCOPE" {
				kids, _ := list(n["scope_children"])
				all := len(kids) > 0
				failed := false
				for _, k := range kids {
					ch := obj(ns[k])
					all = all && ch["status"] == "COMPLETED"
					failed = failed || ch["status"] == "FAILED"
				}
				if all && status != "COMPLETED" {
					n["status"] = "COMPLETED"
					n["completed_at"] = time.Now().UTC().Format(time.RFC3339Nano)
					changed = true
				} else if failed && status != "FAILED" {
					n["status"] = "FAILED"
					changed = true
				}
				continue
			}
			if status != "READY" && status != "LOCKED" {
				continue
			}
			ready := true
			deps, _ := list(n["dependencies"])
			for _, d := range deps {
				ready = ready && obj(ns[d])["status"] == "COMPLETED"
			}
			next := "LOCKED"
			if ready {
				next = "READY"
			}
			if next != status {
				n["status"] = next
				changed = true
			}
		}
		if !changed {
			break
		}
	}
}
func readGraph(path string) (graph, []byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > MaxPlan {
		return nil, nil, errors.New("invalid plan file or size")
	}
	b, e := os.ReadFile(path)
	if e != nil || len(b) > MaxPlan {
		return nil, nil, errors.New("plan read failed or budget exceeded")
	}
	var g graph
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if e = d.Decode(&g); e != nil {
		return nil, nil, e
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil, nil, errors.New("one plan JSON object required")
	}
	if e = validate(g); e != nil {
		return nil, nil, e
	}
	return g, b, nil
}
func parseFlags(args []string) (map[string][]string, error) {
	if len(args) > 128 || len(args)%2 != 0 {
		return nil, errors.New("bounded flag/value pairs required")
	}
	m := map[string][]string{}
	for i := 0; i < len(args); i += 2 {
		if !strings.HasPrefix(args[i], "--") || len(args[i+1]) > 100000 {
			return nil, errors.New("invalid librarian argument")
		}
		m[args[i]] = append(m[args[i]], args[i+1])
		if len(m[args[i]]) > 1 && args[i] != "--artifact" {
			return nil, errors.New("duplicate flag")
		}
	}
	return m, nil
}
func dataFile(root, path string) ([]byte, error) {
	w, e := workspace.Open(root)
	if e != nil {
		return nil, e
	}
	if filepath.IsAbs(path) {
		path, e = filepath.Rel(w.Root, path)
		if e != nil {
			return nil, e
		}
	}
	s, e := w.Read(filepath.ToSlash(path), MaxPlan)
	return []byte(s), e
}
func (l Librarian) Call(ctx context.Context, root, plan, command string, args []string) (string, error) {
	if e := ctx.Err(); e != nil {
		return "", e
	}
	plan, e := Resolve(root, plan)
	if e != nil {
		return "", e
	}
	flags, e := parseFlags(args)
	if e != nil {
		return "", e
	}
	get := func(k string) string {
		v := flags[k]
		if len(v) > 0 {
			return v[0]
		}
		return ""
	}
	unlock := workspace.LockDocument(plan)
	defer unlock()
	lock, e := store.LockDocument(plan + ".axenra-lock")
	if e != nil {
		return "", e
	}
	defer lock.Close()
	g, before, e := readGraph(plan)
	if e != nil {
		return "", e
	}
	version := graphVersion(g)
	meta := metadata(g)
	meta["graph_version"] = version
	ns := obj(g["nodes"])
	id := get("--node-id")
	n := obj(ns[id])
	now := time.Now().UTC().Format(time.RFC3339Nano)
	required := func(v, label string) error {
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("%s required", label)
		}
		return nil
	}
	switch command {
	case "atp-read-graph":
		if get("--view-mode") == "local" {
			if n == nil {
				return "", errors.New("node required")
			}
			deps, _ := list(n["dependencies"])
			out := map[string]any{"meta": meta, "node_id": id, "node": n, "dependencies": map[string]any{}}
			for _, d := range deps {
				out["dependencies"].(map[string]any)[d] = ns[d]
			}
			b, _ := json.MarshalIndent(out, "", "  ")
			return string(b), nil
		}
		b, _ := json.MarshalIndent(g, "", "  ")
		return string(b), nil
	case "atp-status-summary":
		counts := map[string]int{}
		for _, raw := range ns {
			n := obj(raw)
			key := str(n["status"])
			if closed(n) {
				key = str(n["future_state"])
			}
			counts[key]++
		}
		b, _ := json.Marshal(map[string]any{"meta": meta, "counts": counts, "nodes": len(ns)})
		return string(b), nil
	case "atp-activate-project":
		if e = required(get("--actor-id"), "actor ID"); e != nil {
			return "", e
		}
		if e = required(get("--reason"), "reason"); e != nil {
			return "", e
		}
		meta["project_status"] = "ACTIVE"
		meta["activated_by"] = get("--actor-id")
		meta["activation_reason"] = get("--reason")
		meta["activated_at"] = now
	case "atp-claim-task":
		if meta["project_status"] != "ACTIVE" {
			return "", errors.New("activate project before claiming")
		}
		worker := get("--agent-id")
		if e = required(worker, "agent ID"); e != nil {
			return "", e
		}
		refresh(g)
		if id == "" {
			for _, key := range ordered(ns) {
				candidate := obj(ns[key])
				if candidate["status"] == "READY" && candidate["type"] != "SCOPE" && !closed(candidate) {
					id = key
					n = candidate
					break
				}
			}
		}
		if n == nil || n["status"] != "READY" || n["type"] == "SCOPE" || closed(n) {
			return "", errors.New("node is not ready")
		}
		n["status"] = "CLAIMED"
		n["worker_id"] = worker
		n["started_at"] = now
	case "atp-release-claim":
		if n == nil || n["status"] != "CLAIMED" || n["worker_id"] != get("--agent-id") {
			return "", errors.New("claim ownership mismatch")
		}
		if e = required(get("--reason"), "release reason"); e != nil {
			return "", e
		}
		n["status"] = "READY"
		n["release_reason"] = get("--reason")
		delete(n, "worker_id")
		delete(n, "started_at")
	case "atp-complete-task":
		if n == nil || n["type"] == "SCOPE" || n["status"] != "CLAIMED" {
			return "", errors.New("claimed leaf node required")
		}
		if worker := get("--agent-id"); worker != "" && worker != n["worker_id"] {
			return "", errors.New("claim ownership mismatch")
		}
		report := get("--report")
		if file := get("--report-file"); file != "" {
			if report != "" {
				return "", errors.New("choose report or report-file")
			}
			data, e := dataFile(root, file)
			if e != nil {
				return "", e
			}
			report = string(data)
		}
		if e = required(report, "completion report"); e != nil {
			return "", e
		}
		status := get("--status")
		if status == "" || status == "DONE" {
			status = "COMPLETED"
		}
		if status != "COMPLETED" && status != "FAILED" {
			return "", errors.New("completion status must be DONE or FAILED")
		}
		n["status"] = status
		n["report"] = report
		n["artifacts"] = arr(flags["--artifact"])
		n["completed_at"] = now
		n["judged_by"] = get("--judge-id")
		n["last_worker_id"] = n["worker_id"]
		delete(n, "worker_id")
	case "atp-decompose-task":
		id = get("--parent-id")
		n = obj(ns[id])
		if n == nil || n["type"] == "SCOPE" || closed(n) || (n["status"] != "READY" && n["status"] != "CLAIMED") {
			return "", errors.New("ready or claimed leaf parent required")
		}
		data, e := dataFile(root, get("--subtasks-file"))
		if e != nil {
			return "", e
		}
		var children []map[string]any
		if e = json.Unmarshal(data, &children); e != nil || len(children) == 0 {
			return "", errors.New("nonempty subtasks array required")
		}
		ids := []string{}
		for _, ch := range children {
			key := str(ch["id"])
			if key == "" || ns[key] != nil {
				return "", errors.New("new unique subtask ID required")
			}
			delete(ch, "id")
			if ch["dependencies"] == nil {
				ch["dependencies"] = n["dependencies"]
			}
			ch["status"] = "LOCKED"
			ch["parent_id"] = id
			delete(ch, "worker_id")
			ns[key] = ch
			ids = append(ids, key)
		}
		n["type"] = "SCOPE"
		n["scope_children"] = arr(ids)
		n["status"] = "LOCKED"
		delete(n, "worker_id")
	case "atp-apply-future-patch":
		if get("--expected-graph-version") != version {
			return "", errors.New("graph version conflict")
		}
		if e = required(get("--actor-id"), "actor ID"); e != nil {
			return "", e
		}
		if e = required(get("--reason"), "patch reason"); e != nil {
			return "", e
		}
		for _, raw := range ns {
			if obj(raw)["status"] == "CLAIMED" {
				return "", errors.New("release claims before patching future nodes")
			}
		}
		data, e := dataFile(root, get("--patch-file"))
		if e != nil {
			return "", e
		}
		var patch map[string]json.RawMessage
		if json.Unmarshal(data, &patch) != nil {
			return "", errors.New("invalid patch")
		}
		for key := range patch {
			if !contains([]string{"add_nodes", "update_nodes", "rewire_edges", "close_nodes"}, key) {
				return "", fmt.Errorf("unknown patch field %s", key)
			}
		}
		editable := func(key string) (map[string]any, error) {
			v := obj(ns[key])
			if v == nil || closed(v) || (v["status"] != "READY" && v["status"] != "LOCKED") {
				return nil, errors.New("only open future nodes can be patched")
			}
			return v, nil
		}
		for _, kind := range []string{"add_nodes", "update_nodes", "rewire_edges"} {
			raw, ok := patch[kind]
			if !ok {
				continue
			}
			var rows []map[string]any
			if json.Unmarshal(raw, &rows) != nil {
				return "", errors.New("patch operation array required")
			}
			for _, row := range rows {
				key := str(row["id"])
				if key == "" {
					key = str(row["node_id"])
				}
				if kind == "add_nodes" {
					if key == "" || ns[key] != nil {
						return "", errors.New("new unique node ID required")
					}
					delete(row, "id")
					delete(row, "node_id")
					if row["status"] == nil {
						row["status"] = "LOCKED"
					}
					if row["status"] != "LOCKED" && row["status"] != "READY" {
						return "", errors.New("new node must be future work")
					}
					ns[key] = row
					continue
				}
				target, e := editable(key)
				if e != nil {
					return "", e
				}
				for k, v := range row {
					if k == "id" || k == "node_id" {
						continue
					}
					if kind == "rewire_edges" {
						if k != "dependencies" {
							return "", errors.New("rewire only accepts dependencies")
						}
					} else if !contains([]string{"title", "instruction", "context", "reasoning_effort"}, k) {
						return "", fmt.Errorf("immutable patch field %s", k)
					}
					target[k] = v
				}
			}
		}
		if raw, ok := patch["close_nodes"]; ok {
			var entries []any
			if json.Unmarshal(raw, &entries) != nil {
				return "", errors.New("close_nodes array required")
			}
			for _, v := range entries {
				key := str(v)
				state := "SUPERSEDED"
				r := obj(v)
				if r != nil {
					key = str(r["id"])
					if s := str(r["future_state"]); s != "" {
						state = s
					}
				}
				if state != "CLOSED" && state != "SUPERSEDED" {
					return "", errors.New("invalid future state")
				}
				target, e := editable(key)
				if e != nil {
					return "", e
				}
				target["future_state"] = state
				if r != nil && r["superseded_by"] != nil {
					target["superseded_by"] = r["superseded_by"]
				}
			}
		}
		meta["future_patched_by"] = get("--actor-id")
		meta["future_patch_reason"] = get("--reason")
		meta["future_patched_at"] = now
	default:
		return "", errors.New("unsupported native ATP command")
	}
	if e = ctx.Err(); e != nil {
		return "", e
	}
	if e = validate(g); e != nil {
		return "", e
	}
	refresh(g)
	meta["updated_at"] = now
	meta["graph_version"] = graphVersion(g)
	out, e := json.MarshalIndent(g, "", "  ")
	if e != nil || len(out) > MaxPlan {
		return "", errors.New("resulting plan exceeds budget")
	}
	// Detect non-cooperating edits made before the final write. OS locks are
	// advisory on Unix and do not constitute a filesystem sandbox.
	current, e := os.ReadFile(plan)
	if e != nil || !bytes.Equal(before, current) {
		return "", errors.New("plan changed during mutation")
	}
	info, e := os.Stat(plan)
	if e != nil {
		return "", e
	}
	if e = store.Atomic(plan, out, info.Mode().Perm()); e != nil {
		return "", e
	}
	return string(out), nil
}
