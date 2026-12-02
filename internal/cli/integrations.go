package cli

import (
	"axenra.local/app/internal/store"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// wake is an explicit process-start permission, never hidden inside an arbitrary
// HTTP request. SSH executes the same pinned CLI with bounded JSON over stdin.
func wakeCommand(args []string) error {
	f := flag.NewFlagSet("wake", flag.ContinueOnError)
	data := f.String("data", "", "Local controller data")
	profile := f.String("profile", "", "Reviewed controller profile")
	chatID := f.String("chat", "", "Chat to prepare after the controller starts")
	pinned := f.String("controller-id", "", "Expected existing controller identity; required by remote profiles")
	if e := f.Parse(args); e != nil {
		return e
	}
	p, e := loadProfile(*profile, *data)
	if e != nil {
		return e
	}
	if *pinned != "" {
		p.ControllerID = *pinned
	}
	if *chatID != "" && !store.ValidID(*chatID) {
		return errors.New("invalid chat ID")
	}
	if p.SSH != "" {
		c := client{p: p}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		return c.sshRun(ctx, "wake", []string{"--data", p.RemoteData, "--chat", *chatID, "--controller-id", p.ControllerID}, nil)
	}
	if p.Data == "" {
		return errors.New("forwarded profiles cannot start a remote process; keep the target service running or use an explicit SSH profile")
	}
	if p.ControllerID != "" {
		b, err := os.ReadFile(filepath.Join(p.Data, "instance-id.json"))
		if err != nil {
			return fmt.Errorf("pinned controller identity unavailable: %w", err)
		}
		var id string
		if json.Unmarshal(b, &id) != nil || id != p.ControllerID {
			return errors.New("controller identity mismatch; nothing started")
		}
	}
	c := client{p: p}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var health any
	if e = c.do(ctx, "GET", "/v1/health", nil, &health); e != nil {
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		cmd := exec.CommandContext(ctx, exe, "start", "--data", p.Data, "--no-ui")
		if out, e := cmd.CombinedOutput(); e != nil {
			return fmt.Errorf("cold start: %w: %s", e, string(out))
		}
	}
	if *chatID != "" {
		var out any
		if e = c.do(ctx, "POST", "/v1/ensure?chatId="+*chatID, map[string]any{}, &out); e != nil {
			return e
		}
		return writeJSON(out)
	}
	if e = c.do(ctx, "GET", "/v1/health", nil, &health); e != nil {
		return e
	}
	return writeJSON(health)
}

// vscode emits declarative process tasks, not another application runtime. The
// workspace owner reviews installation; existing tasks.json is never overwritten.
func vscodeCommand(args []string) error {
	f := flag.NewFlagSet("vscode", flag.ContinueOnError)
	out := f.String("out", "axenra.tasks.json", "New output file (never overwrites)")
	profile := f.String("profile", "", "Reviewed controller profile")
	chat := f.String("chat", "", "Bound conversation ID")
	exe := f.String("cli", "axenra", "CLI available on the task execution host")
	if e := f.Parse(args); e != nil {
		return e
	}
	if !store.ValidID(*chat) {
		return errors.New("--chat required")
	}
	if strings.ContainsAny(*exe, "\r\n") {
		return errors.New("invalid executable")
	}
	prefix := []string{}
	if *profile != "" {
		prefix = []string{"--profile", *profile}
	}
	task := func(label string, args []string) any {
		return map[string]any{"label": "AXENRA: " + label, "type": "process", "command": *exe, "args": append(args, prefix...), "problemMatcher": []string{}, "presentation": map[string]any{"reveal": "always", "panel": "dedicated"}, "runOptions": map[string]any{"reevaluateOnRerun": false}, "options": map[string]any{"cwd": "${workspaceFolder}"}}
	}
	value := map[string]any{"version": "2.0.0", "tasks": []any{
		task("wake and prepare bound chat", []string{"wake", "--chat", *chat}),
		task("send a goal", []string{"chat", "send", "--chat", *chat, "--text", "${input:axenraGoal}"}),
		task("send reviewed request file", []string{"chat", "send", "--request-file", "${input:axenraRequestFile}"}),
		task("watch request", []string{"chat", "watch", "--request-id", "${input:axenraRequestID}"}),
		task("focus native ChatGPT window", []string{"chat", "focus", "--chat", *chat}),
		task("list conversations", []string{"chat", "list"}),
	}, "inputs": []any{map[string]any{"id": "axenraGoal", "type": "promptString", "description": "Goal to send to this explicitly bound ordinary ChatGPT conversation"}, map[string]any{"id": "axenraRequestFile", "type": "promptString", "description": "Path to reviewed JSON request (keep its request ID for safe retries)"}, map[string]any{"id": "axenraRequestID", "type": "promptString", "description": "Persistent request ID to observe; never creates a new send"}}}
	b, e := json.MarshalIndent(value, "", "  ")
	if e != nil {
		return e
	}
	path, e := filepath.Abs(*out)
	if e != nil {
		return e
	}
	file, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	if _, e = file.Write(b); e != nil {
		file.Close()
		return e
	}
	if e = file.Close(); e != nil {
		return e
	}
	return writeJSON(map[string]any{"file": path, "instructions": "Review and merge tasks into .vscode/tasks.json. Remote-SSH tasks execute remotely: choose an explicit profile pointing back to the desktop controller. No keys or tokens are embedded."})
}
