// Command smoke qualifies a built local binary against disposable data only.
// It never launches ChatGPT, uses a login, or connects to an SSH server.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type check struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail,omitempty"`
}

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run() error {
	binary := flag.String("binary", "release/platforms/linux-amd64/axenra", "Exact built executable")
	output := flag.String("out", "release/validation/binary-smoke.json", "Report path")
	flag.Parse()
	exe, e := filepath.Abs(*binary)
	if e != nil {
		return e
	}
	root, e := os.MkdirTemp("", "axenra-release-smoke-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(root)
	data, work := filepath.Join(root, "private"), filepath.Join(root, "workspace")
	if e = os.Mkdir(work, 0700); e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(work, "sample.txt"), []byte("before\n"), 0750); e != nil {
		return e
	}
	log, e := os.Create(filepath.Join(root, "daemon.log"))
	if e != nil {
		return e
	}
	defer log.Close()
	cmd := exec.Command(exe, "serve", "--data", data, "--listen", "127.0.0.1:0", "--mcp-listen", "127.0.0.1:0")
	cmd.Stdout, cmd.Stderr = log, log
	if e = cmd.Start(); e != nil {
		return e
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() { _ = cmd.Process.Kill() }()
	var ready struct {
		URL        string `json:"url"`
		MCPURL     string `json:"mcpURL"`
		InstanceID string `json:"instanceId"`
		TokenFile  string `json:"tokenFile"`
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		raw, _ := os.ReadFile(filepath.Join(data, "service.json"))
		if json.Unmarshal(raw, &ready) == nil && ready.URL != "" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if ready.URL == "" {
		return errors.New("daemon readiness not published")
	}
	token, e := os.ReadFile(ready.TokenFile)
	if e != nil {
		return e
	}
	checks := []check{}
	record := func(name string, ok bool, detail string) { checks = append(checks, check{name, ok, detail}) }
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect refused") }}
	request := func(base, method, path string, body any, auth bool) (int, any, error) {
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		req, e := http.NewRequest(method, base+path, bytes.NewReader(b))
		if e != nil {
			return 0, nil, e
		}
		req.Header.Set("Content-Type", "application/json")
		if auth {
			req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
			req.Header.Set("X-AXENRA-Expected-Instance", ready.InstanceID)
		}
		resp, e := client.Do(req)
		if e != nil {
			return 0, nil, e
		}
		defer resp.Body.Close()
		raw, e := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if e != nil {
			return 0, nil, e
		}
		var v any
		_ = json.Unmarshal(raw, &v)
		return resp.StatusCode, v, nil
	}
	status, v, e := request(ready.URL, "GET", "/v1/health", nil, true)
	obj, _ := v.(map[string]any)
	record("authenticated health and pinned identity", e == nil && status == 200 && obj["instanceId"] == ready.InstanceID, "")
	record("production flag remains false", obj["productionQualified"] == false, "")
	status, _, _ = request(ready.URL, "GET", "/v1/health", nil, false)
	record("anonymous admin refused", status == 401, "")
	for _, path := range []string{"/", "/v1/health", "/v1/files", "/v1/tasks", "/v1/machines", "/v1/machines/ticket", "/mcp/invalid"} {
		status, _, _ = request(ready.MCPURL, "GET", path, nil, false)
		record("tools-only listener rejects "+path, status >= 400, "")
	}
	status, _, e = request(ready.URL, "POST", "/v1/sessions", map[string]any{"id": "smoke-work", "name": "Smoke workspace", "workspace": work, "allowExec": true}, true)
	record("register explicit workspace", e == nil && status == 200, "")
	status, v, e = request(ready.URL, "POST", "/v1/files", map[string]any{"session": "smoke-work", "action": "read", "path": "sample.txt"}, true)
	doc, _ := v.(map[string]any)
	record("read revisioned file", e == nil && status == 200 && doc["content"] == "before\n" && doc["revision"] != "", "")
	status, _, _ = request(ready.URL, "POST", "/v1/files", map[string]any{"session": "smoke-work", "action": "save", "path": "sample.txt", "content": "after\n", "expectedRevision": doc["revision"]}, true)
	raw, _ := os.ReadFile(filepath.Join(work, "sample.txt"))
	record("save exact revision", status == 200 && string(raw) == "after\n", "")
	status, _, _ = request(ready.URL, "POST", "/v1/files", map[string]any{"session": "smoke-work", "action": "save", "path": "sample.txt", "content": "overwrite", "expectedRevision": doc["revision"]}, true)
	record("stale revision refuses overwrite", status == 409, "")
	fi, _ := os.Stat(filepath.Join(work, "sample.txt"))
	if runtime.GOOS != "windows" {
		record("file permissions preserved", fi.Mode().Perm() == 0750, "")
	}
	status, v, e = request(ready.URL, "POST", "/v1/chats", map[string]any{"binding": map[string]any{"id": "smoke-chat", "account": "default", "session": "smoke-work", "name": "Disposable binding"}, "expectedRevision": 0}, true)
	record("register ordinary chat without sending", e == nil && status == 200, "")
	status, v, _ = request(ready.URL, "GET", "/v1/inputs?chatId=smoke-chat", nil, true)
	requests, _ := v.([]any)
	record("no dummy message or model inference", status == 200 && len(requests) == 0, "")
	status, _, _ = request(ready.URL, "POST", "/v1/runs", map[string]any{"provider": "anything", "prompt": "must refuse"}, true)
	record("legacy inference route refused", status >= 400, "")
	if runtime.GOOS != "windows" {
		status, _, e = request(ready.URL, "POST", "/v1/jobs", map[string]any{"id": "smoke-job", "session": "smoke-work", "program": "/bin/sh", "args": []string{"-c", "printf smoke-ok"}, "seconds": 5}, true)
		record("explicit user job admitted", e == nil && status == 200, "")
		phase := ""
		for i := 0; i < 100; i++ {
			_, v, _ = request(ready.URL, "GET", "/v1/jobs?session=smoke-work", nil, true)
			a, _ := v.([]any)
			if len(a) > 0 {
				j, _ := a[0].(map[string]any)
				phase, _ = j["state"].(string)
				if phase != "running" {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		record("job reaches completed outcome", phase == "completed", phase)
	}

	status, v, e = request(ready.URL, "GET", "/v1/machines", nil, true)
	inventory, _ := v.(map[string]any)
	machines, _ := inventory["machines"].([]any)
	record("passive machine inventory without remote probing", e == nil && status == 200 && len(machines) == 1, "")
	definition := map[string]any{"id": "smoke-task", "session": "smoke-work", "title": "Never opened browser fixture", "url": "about:blank", "checks": []any{map[string]any{"kind": "title", "expected": "fixture"}}}
	status, v, e = request(ready.URL, "POST", "/v1/tasks", definition, true)
	envelope, _ := v.(map[string]any)
	task, _ := envelope["task"].(map[string]any)
	record("persist queued task without browser startup", e == nil && status == 200 && task["state"] == "queued", "")
	status, v, _ = request(ready.URL, "POST", "/v1/tasks", definition, true)
	envelope, _ = v.(map[string]any)
	record("task definition replay preserves identity", status == 200 && envelope["replayed"] == true, "")
	status, _, _ = request(ready.URL, "POST", "/v1/tasks/action", map[string]any{"id": "smoke-task", "revision": 99, "requestId": "stale-open", "action": "open"}, true)
	record("stale task revision rejected before browser action", status == 409, "")
	status, _, _ = request(ready.URL, "PUT", "/v1/machines/desktops", map[string]any{"session": "smoke-work", "address": "192.0.2.1:5901", "dedicated": true}, true)
	record("non-loopback desktop endpoint refused", status >= 400, "")
	status, v, _ = request(ready.URL, "GET", "/v1/mcp-surface", nil, true)
	surface, _ := v.(map[string]any)
	record("full MCP compatibility default", status == 200 && surface["mode"] == "full", "")
	status, v, _ = request(ready.URL, "PUT", "/v1/mcp-surface", map[string]any{"mode": "compact"}, true)
	surface, _ = v.(map[string]any)
	record("explicit compact MCP surface applied", status == 200 && surface["mode"] == "compact", "")
	out, e := exec.Command(exe, "chat", "list", "--data", data).Output()
	record("packaged CLI discovers running controller", e == nil && bytes.Contains(out, []byte("smoke-chat")), "")
	status, _, _ = request(ready.URL, "POST", "/v1/daemon/stop", nil, true)
	record("authenticated graceful stop", status == 200, "")
	select {
	case e = <-done:
		record("daemon exits cleanly", e == nil, "")
	case <-time.After(10 * time.Second):
		record("daemon exits cleanly", false, "deadline")
	}
	failed := 0
	for _, c := range checks {
		if !c.Passed {
			failed++
		}
	}
	binaryBytes, readErr := os.ReadFile(exe)
	if readErr != nil {
		return readErr
	}
	binaryHash := sha256.Sum256(binaryBytes)
	report := map[string]any{"binarySHA256": hex.EncodeToString(binaryHash[:]), "host": runtime.GOOS + "/" + runtime.GOARCH, "binary": filepath.ToSlash(*binary), "checks": checks, "passed": len(checks) - failed, "failed": failed, "actualAccountUsed": false, "sshServerUsed": false, "productionQualified": false, "at": time.Now().UTC()}
	b, _ := json.MarshalIndent(report, "", "  ")
	if e = os.MkdirAll(filepath.Dir(*output), 0755); e != nil {
		return e
	}
	if e = os.WriteFile(*output, append(b, '\n'), 0644); e != nil {
		return e
	}
	if failed > 0 {
		return fmt.Errorf("%d/%d smoke checks failed: %s", failed, len(checks), *output)
	}
	fmt.Printf("%d/%d smoke checks passed\n", len(checks), len(checks))
	return nil
}
