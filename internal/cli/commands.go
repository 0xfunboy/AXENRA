// Package cli is the sole launcher, client and SSH control implementation.
package cli

import (
	"axenra.local/app/internal/browser"
	"axenra.local/app/internal/chat"
	"axenra.local/app/internal/service"
	"axenra.local/app/internal/store"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

const help = `AXENRA 1.1.0-rc.1 | ordinary ChatGPT, Go application

  start [--data DIR] [--no-ui]         Start the local controller, then the app window
  serve [--data DIR]                  Run controller + tools-only MCP listener
  ui [--data DIR]                     Open the existing controller window
  doctor                             Print prerequisites without changing the system
  wake --chat ID                      Start controller and prepare chat, never sends
  vscode --chat ID --out FILE          Generate reviewed VS Code process tasks
  ensure --chat ID                    Prepare browser without sending a dummy prompt
  chat list                          List bound ordinary ChatGPT conversations
  chat new --session ID --name NAME  Create a trusted conversation binding
  chat send --chat ID --text TEXT     Admit a persistent, deduplicated request
  chat watch --request-id ID          Observe outcome, never resend on timeout
  chat stop --request-id ID --turn-id ID
  api --method GET --path /v1/...     Authenticated admin/client operation
  profile --name NAME ...             Save a local/SSH/pinned-forwarded controller
  control-rpc                        Bounded JSON on stdin for an SSH transport
  service install|status|stop         Persistent per-user service
  mcp, call, catalog, version         Tools and compatibility commands

Most client commands accept --data DIR or --profile NAME. Run commands with -h.
No Codex, Work, hosted agent or inference API backend is included.`

func Run(args []string) error {
	if len(args) == 0 {
		fmt.Println(help)
		return nil
	}
	switch args[0] {
	case "start", "ui":
		return launch(args[0], args[1:])
	case "doctor":
		ssh, _ := exec.LookPath("ssh")
		return writeJSON(map[string]any{"version": "1.1.0-rc.1", "goRuntime": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH, "chromium": browser.Executable(), "ssh": ssh, "guiAvailable": runtime.GOOS != "linux" || os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "", "chatBackend": "ordinary-chatgpt-browser", "inferenceAPIs": false, "productionQualified": false})
	case "ensure", "chat", "api", "control-rpc":
		return clientCommand(args)
	case "wake":
		return wakeCommand(args[1:])
	case "vscode":
		return vscodeCommand(args[1:])
	case "profile":
		return profileCommand(args[1:])
	default:
		return legacyRun(args)
	}
}
func clientCommand(args []string) error {
	cmd := args[0]
	rest := args[1:]
	action := ""
	if cmd == "chat" {
		if len(rest) == 0 {
			return errors.New("chat action required")
		}
		action = rest[0]
		rest = rest[1:]
	}
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	data := f.String("data", "", "Controller data directory")
	profile := f.String("profile", "", "Named controller profile")
	chatID := f.String("chat", "", "Bound chat ID")
	session := f.String("session", "", "Registered workspace ID")
	name := f.String("name", "ChatGPT", "Chat name")
	conversation := f.String("url", "", "Existing ordinary ChatGPT conversation URL")
	text := f.String("text", "", "User-authored text")
	stdin := f.Bool("stdin", false, "Read prompt text from stdin")
	requestFile := f.String("request-file", "", "Read complete persistent chat.Input JSON; - means stdin")
	requestID := f.String("request-id", "", "Persistent request ID; generated before network when omitted")
	turnID := f.String("turn-id", "", "Exact observed assistant turn ID")
	revision := f.Uint64("revision", 0, "Expected binding revision")
	method := f.String("method", "GET", "API HTTP method")
	path := f.String("path", "", "API path")
	timeout := f.Duration("timeout", 30*time.Minute, "Watch deadline")
	if e := f.Parse(rest); e != nil {
		return e
	}
	p, e := loadProfile(*profile, *data)
	if e != nil {
		return e
	}
	c := client{p: p}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	var out any
	if cmd == "control-rpc" {
		var env envelope
		dec := json.NewDecoder(io.LimitReader(os.Stdin, 2<<20))
		dec.DisallowUnknownFields()
		if e = dec.Decode(&env); e != nil {
			return e
		}
		var trailing any
		if dec.Decode(&trailing) != io.EOF {
			return errors.New("one JSON control envelope required")
		}
		if env.ControllerID != "" {
			c.p.ControllerID = env.ControllerID
		}
		if e = c.do(ctx, env.Method, env.Path, env.Body, &out); e != nil {
			return e
		}
		return writeJSON(out)
	}
	if cmd == "api" {
		var body any
		if *requestFile != "" {
			if e = readJSONFile(*requestFile, &body); e != nil {
				return e
			}
		}
		if e = c.do(ctx, *method, *path, body, &out); e != nil {
			return e
		}
		return writeJSON(out)
	}
	if cmd == "ensure" {
		if *chatID == "" {
			return errors.New("--chat required")
		}
		if e = c.do(ctx, "POST", "/v1/ensure?chatId="+url.QueryEscape(*chatID), map[string]any{}, &out); e != nil {
			return e
		}
		return writeJSON(out)
	}
	switch action {
	case "list":
		e = c.do(ctx, "GET", "/v1/chats", nil, &out)
	case "new":
		if !store.ValidID(*session) {
			return errors.New("--session required")
		}
		e = c.do(ctx, "POST", "/v1/chats", map[string]any{"binding": chat.Binding{Name: *name, Session: *session, Account: "default", URL: *conversation}, "expectedRevision": 0}, &out)
	case "send":
		var input chat.Input
		if *requestFile != "" {
			if e = readJSONFile(*requestFile, &input); e != nil {
				return e
			}
		} else {
			input = chat.Input{ID: *requestID, ChatID: *chatID, Revision: *revision, Text: *text}
			if *stdin {
				b, err := io.ReadAll(io.LimitReader(os.Stdin, 100001))
				if err != nil {
					return err
				}
				input.Text = string(b)
			}
			if input.ID == "" {
				input.ID = store.ID()
			}
			if input.Revision == 0 {
				var bs []chat.Binding
				if e = c.do(ctx, "GET", "/v1/chats", nil, &bs); e != nil {
					return e
				}
				for _, b := range bs {
					if b.ID == input.ChatID {
						input.Revision = b.Revision
					}
				}
			}
		}
		if e = input.Validate(); e != nil {
			return e
		}
		if e = journalInput(input.ID, input); e != nil {
			return e
		}
		fmt.Fprintln(os.Stderr, "request ID:", input.ID, "(persisted before network; a timeout does not authorize resend)")
		e = c.do(ctx, "POST", "/v1/inputs", input, &out)
	case "watch":
		if !store.ValidID(*requestID) {
			return errors.New("--request-id required")
		}
		last := ""
		for {
			var r chat.Record
			if e = c.do(ctx, "GET", "/v1/inputs?id="+url.QueryEscape(*requestID), nil, &r); e != nil {
				return e
			}
			if r.State != last {
				if e = writeJSON(r); e != nil {
					return e
				}
				last = r.State
			}
			if r.Terminal() {
				if r.State != "completed" {
					return fmt.Errorf("request ended %s: %s", r.State, r.Error)
				}
				return nil
			}
			select {
			case <-ctx.Done():
				return errors.New("observation timed out; request was not resent")
			case <-time.After(time.Second):
			}
		}
	case "stop":
		e = c.do(ctx, "POST", "/v1/chats/stop", map[string]string{"id": *requestID, "turnId": *turnID}, &out)
	case "focus":
		e = c.do(ctx, "POST", "/v1/chats/focus?chatId="+url.QueryEscape(*chatID), map[string]any{}, &out)
	default:
		return errors.New("unknown chat action")
	}
	if e != nil {
		return e
	}
	return writeJSON(out)
}
func readJSONFile(path string, v any) error {
	var rd io.Reader = os.Stdin
	if path != "-" {
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		rd = f
	}
	d := json.NewDecoder(io.LimitReader(rd, 16<<20))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	var extra any
	if e := d.Decode(&extra); e != io.EOF {
		return errors.New("exactly one JSON object required")
	}
	return nil
}
func profileCommand(args []string) error {
	f := flag.NewFlagSet("profile", flag.ContinueOnError)
	p := Profile{}
	f.StringVar(&p.Name, "name", "", "Name")
	f.StringVar(&p.Data, "data", "", "Local data root")
	f.StringVar(&p.URL, "url", "", "Loopback forwarded address")
	f.StringVar(&p.TokenFile, "token-file", "", "Scoped credential file for forwarded control")
	f.StringVar(&p.ControllerID, "controller-id", "", "Expected persistent controller identity")
	f.StringVar(&p.SSH, "ssh", "", "Trusted OpenSSH alias")
	f.StringVar(&p.SSHConfig, "ssh-config", "", "Trusted OpenSSH configuration path")
	f.StringVar(&p.RemoteCLI, "remote-cli", "", "Absolute POSIX remote CLI path")
	f.StringVar(&p.RemoteData, "remote-data", "", "Absolute remote data root")
	if e := f.Parse(args); e != nil {
		return e
	}
	if !store.ValidID(p.Name) {
		return errors.New("profile name required")
	}
	modes := 0
	for _, v := range []string{p.Data, p.URL, p.SSH} {
		if v != "" {
			modes++
		}
	}
	if modes != 1 {
		return errors.New("choose exactly one local data, forwarded URL or SSH profile")
	}
	if p.URL != "" && (p.TokenFile == "" || p.ControllerID == "") {
		return errors.New("forwarded profile needs scoped token file and controller identity")
	}
	if p.SSH != "" && (p.RemoteCLI == "" || p.RemoteData == "" || p.ControllerID == "") {
		return errors.New("SSH profile needs remote CLI/data and pinned controller ID")
	}
	profiles := map[string]Profile{}
	if b, e := os.ReadFile(profilePath()); e == nil {
		if e = json.Unmarshal(b, &profiles); e != nil {
			return e
		}
	}
	profiles[p.Name] = p
	b, e := json.MarshalIndent(profiles, "", "  ")
	if e != nil {
		return e
	}
	if e = store.Atomic(profilePath(), b, 0600); e != nil {
		return e
	}
	return writeJSON(p)
}
func launch(cmd string, args []string) error {
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	data := f.String("data", defaultData(), "Controller data root")
	noUI := f.Bool("no-ui", false, "Do not open window")
	chrome := f.String("chromium", "", "Chromium executable")
	if e := f.Parse(args); e != nil {
		return e
	}
	abs, e := filepath.Abs(*data)
	if e != nil {
		return e
	}
	c := client{p: Profile{Data: abs}}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	var health map[string]any
	e = c.do(ctx, "GET", "/v1/health", nil, &health)
	if e != nil && cmd == "start" {
		if e = os.MkdirAll(abs, 0700); e != nil {
			return e
		}
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		log, e := os.OpenFile(filepath.Join(abs, "launcher.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if e != nil {
			return e
		}
		argv := []string{"serve", "--data", abs}
		if *chrome != "" {
			argv = append(argv, "--chromium", *chrome)
		}
		proc := exec.Command(exe, argv...)
		detach(proc)
		proc.Stdout = log
		proc.Stderr = log
		proc.Stdin = nil
		if e = proc.Start(); e != nil {
			log.Close()
			return e
		}
		log.Close()
		_ = proc.Process.Release()
		for {
			if e = c.do(ctx, "GET", "/v1/health", nil, &health); e == nil {
				break
			}
			select {
			case <-ctx.Done():
				return fmt.Errorf("controller did not start; inspect %s: %w", filepath.Join(abs, "launcher.log"), e)
			case <-time.After(150 * time.Millisecond):
			}
		}
	} else if e != nil {
		return e
	}
	if *noUI {
		return writeJSON(health)
	}
	exe := *chrome
	if exe == "" {
		exe = browser.Executable()
	}
	if exe == "" {
		return errors.New("Chromium/Chrome not found; controller started without a window")
	}
	if runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("gui_unavailable: run on an interactive desktop; controller remains available")
	}
	var ticket struct {
		Ticket string `json:"ticket"`
	}
	if e = c.do(ctx, "POST", "/v1/ui-ticket", map[string]any{}, &ticket); e != nil {
		return e
	}
	info, e := service.Load(abs)
	if e != nil {
		return e
	}
	argv := []string{"--app=" + info.URL + "/#ticket=" + url.QueryEscape(ticket.Ticket), "--user-data-dir=" + filepath.Join(abs, "ui-browser"), "--no-first-run", "--no-default-browser-check"}
	window := exec.Command(exe, argv...)
	detach(window)
	if e = window.Start(); e != nil {
		return e
	}
	_ = window.Process.Release()
	fmt.Println("AXENRA window opened. Controller:", info.URL)
	return nil
}
