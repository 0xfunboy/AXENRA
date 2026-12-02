//go:build js && wasm

// The entire interactive application UI is authored in Go and compiled to WASM.
// Only Go's standard wasm_exec.js and a nine-line loader execute as JS glue.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"syscall/js"
	"time"
)

type object = map[string]any

var doc = js.Global().Get("document")
var handlers = map[int]js.Func{}
var handlerSeq int
var mu sync.Mutex
var selectedChat, selectedSession, selectedHost, workTab, openFile, revision, original, fileSession string
var selectedChatRevision float64
var chatLive, workLive bool
var attachments = []string{}
var chats, hosts, sessions, profiles []object
var lastRecords []object
var fileAfter string
var fileGeneration, openGeneration uint64
var modalApply func(string) error
var authenticated bool
var lang = "en"

func el(id string) js.Value    { return doc.Call("getElementById", id) }
func value(id string) string   { return el(id).Get("value").String() }
func setText(id, text string)  { el(id).Set("textContent", text) }
func setValue(id, text string) { el(id).Set("value", text) }
func hide(id string, v bool)   { el(id).Get("classList").Call("toggle", "hidden", v) }
func element(tag, text string) js.Value {
	e := doc.Call("createElement", tag)
	if text != "" {
		e.Set("textContent", text)
	}
	return e
}
func appendTo(parent js.Value, tag, text string) js.Value {
	e := element(tag, text)
	parent.Call("appendChild", e)
	return e
}
func clear(id string) {
	root := el(id)
	nodes := root.Call("querySelectorAll", "[data-go-handlers]")
	for i := 0; i < nodes.Length(); i++ {
		node := nodes.Index(i)
		for _, id := range strings.Split(node.Call("getAttribute", "data-go-handlers").String(), ",") {
			n, _ := strconv.Atoi(id)
			if f, ok := handlers[n]; ok {
				f.Release()
				delete(handlers, n)
			}
		}
	}
	root.Set("textContent", "")
}
func onValue(e js.Value, event string, fn func(js.Value)) {
	f := js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) > 0 {
			fn(args[0])
		} else {
			fn(js.Undefined())
		}
		return nil
	})
	handlerSeq++
	handlers[handlerSeq] = f
	if e.Get("setAttribute").Type() == js.TypeFunction {
		ids := e.Call("getAttribute", "data-go-handlers")
		text := ""
		if !ids.IsNull() {
			text = ids.String() + ","
		}
		e.Call("setAttribute", "data-go-handlers", text+strconv.Itoa(handlerSeq))
	}
	e.Call("addEventListener", event, f)
}
func button(id string, fn func() error) {
	onValue(el(id), "click", func(js.Value) {
		go func() {
			if e := fn(); e != nil {
				notify(e.Error(), true)
			}
		}()
	})
}
func dynamicButton(parent js.Value, label string, fn func() error) js.Value {
	b := appendTo(parent, "button", label)
	onValue(b, "click", func(js.Value) {
		go func() {
			if e := fn(); e != nil {
				notify(e.Error(), true)
			}
		}()
	})
	return b
}
func notify(s string, bad bool) {
	setText("notification", s)
	el("notification").Get("classList").Call("toggle", "error", bad)
	old := el("activity-log").Get("textContent").String()
	lines := strings.Split(old, "\n")
	if len(lines) > 35 {
		lines = lines[:35]
	}
	setText("activity-log", time.Now().Format("15:04:05")+" "+s+"\n"+strings.Join(lines, "\n"))
}
func api(method, p string, in any, out any) error {
	var body io.Reader
	if in != nil {
		b, e := json.Marshal(in)
		if e != nil {
			return e
		}
		body = bytes.NewReader(b)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, method, js.Global().Get("location").Get("origin").String()+p, body)
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	resp, e := http.DefaultClient.Do(req)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if e != nil {
		return e
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var problem object
		_ = json.Unmarshal(b, &problem)
		return fmt.Errorf("%d: %s", resp.StatusCode, str(problem, "error"))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}
func str(o object, k string) string     { v, _ := o[k].(string); return v }
func number(o object, k string) float64 { v, _ := o[k].(float64); return v }
func truth(o object, k string) bool     { v, _ := o[k].(bool); return v }
func obj(o object, k string) object     { v, _ := o[k].(map[string]any); return v }
func arr(v any) []object {
	out := []object{}
	if a, ok := v.([]any); ok {
		for _, x := range a {
			if o, ok := x.(map[string]any); ok {
				out = append(out, o)
			}
		}
	}
	return out
}
func pretty(v any) string { b, _ := json.MarshalIndent(v, "", "  "); return string(b) }
func uuid() string        { b := make([]byte, 16); _, _ = rand.Read(b); return hex.EncodeToString(b) }
func ask(label, initial string) (string, bool) {
	v := js.Global().Call("prompt", label, initial)
	if v.IsNull() {
		return "", false
	}
	return v.String(), true
}
func confirm(s string) bool { return js.Global().Call("confirm", s).Bool() }
func modal(title, help, text string, apply func(string) error) {
	setText("modal-title", title)
	setText("modal-help", help)
	setValue("modal-text", text)
	modalApply = apply
	hide("modal-apply", apply == nil)
	el("modal-text").Set("readOnly", apply == nil)
	el("modal").Call("showModal")
}
func pane(name string) {
	activePane = name
	for _, n := range []string{"browser", "tasks", "files", "machines", "project", "jobs", "evidence"} {
		hide("pane-"+n, n != name)
		id := "tab-" + n
		if n == "project" {
			id = "tab-project"
		}
		el(id).Get("classList").Call("toggle", "selected", n == name)
	}
}
func requireChat() error {
	if selectedChat == "" {
		return errors.New("Select a ChatGPT conversation first")
	}
	return nil
}
func requireSession() error {
	if selectedSession == "" {
		return errors.New("Select a registered workspace first")
	}
	return nil
}
func currentChat() object {
	for _, b := range chats {
		if str(b, "id") == selectedChat {
			return b
		}
	}
	return nil
}
func unsaved() bool { return openFile != "" && value("editor") != original }
func login(ticket, token, username string) error {
	var out any
	payload := object{"ticket": ticket, "token": token, "password": token}
	if username != "" {
		payload["username"] = username
	}
	if e := api("POST", "/v1/ui/login", payload, &out); e != nil {
		return e
	}
	return initData()
}
func initData() error {
	var health object
	if e := api("GET", "/v1/health", nil, &health); e != nil {
		return e
	}
	authenticated = true
	hide("login", true)
	hide("app", false)
	setText("identity", "CONTROLLER / "+str(health, "instanceId"))
	setText("connection-status", "Controller connected")
	return refresh()
}
func refresh() error {
	var cfg object
	if e := api("GET", "/v1/config", nil, &cfg); e != nil {
		return e
	}
	if e := api("GET", "/v1/chats", nil, &chats); e != nil {
		return e
	}
	hosts = arr(cfg["hosts"])
	sessions = arr(cfg["sessions"])
	_ = api("GET", "/v1/task-profiles", nil, &profiles)
	for _, b := range chats {
		if str(b, "id") == selectedChat {
			selectedChatRevision = number(b, "revision")
		}
	}
	renderChats()
	renderHosts()
	renderSessions()
	renderProfiles()
	renderMachineSessions()
	return nil
}
func renderChats() {
	clear("chats")
	filter := strings.ToLower(value("chat-search"))
	for _, b := range chats {
		b := b
		name := str(b, "name")
		if name == "" {
			name = str(b, "id")
		}
		if !strings.Contains(strings.ToLower(name), filter) {
			continue
		}
		row := appendTo(el("chats"), "div", "")
		row.Set("className", "chat-row")
		label := name
		if truth(b, "pinned") {
			label = "★ " + label
		}
		btn := dynamicButton(row, label, func() error { return selectChat(b) })
		if str(b, "id") == selectedChat {
			btn.Get("classList").Call("add", "selected")
		}
	}
}
func selectChat(b object) error {
	if unsaved() && !confirm("You have unsaved edits. Keep the buffer while switching chat?") {
		return nil
	}
	selectedChat = str(b, "id")
	selectedChatRevision = number(b, "revision")
	selectedSession = str(b, "session")
	resetWorkView()
	setText("chat-title", str(b, "name"))
	setValue("workspace", selectedSession)
	setText("context", "CHAT "+str(b, "name")+" / WORKSPACE "+selectedSession)
	setText("readiness", "Bound revision "+strconv.Itoa(int(selectedChatRevision))+" · tools need explicit control")
	renderChats()
	return requests()
}
func renderSessions() {
	s := el("workspace")
	s.Set("textContent", "")
	o := appendTo(s, "option", "Select workspace")
	o.Set("value", "")
	for _, w := range sessions {
		label := str(w, "name")
		if label == "" {
			label = str(w, "id")
		}
		if str(w, "hostId") != "" {
			label += " [SSH]"
		}
		o := appendTo(s, "option", label)
		o.Set("value", str(w, "id"))
	}
	s.Set("value", selectedSession)
}
func renderHosts() {
	clear("hosts")
	for _, h := range hosts {
		h := h
		row := appendTo(el("hosts"), "div", "")
		row.Set("className", "host")
		t := appendTo(row, "div", str(h, "name")+" / "+str(h, "alias"))
		t.Set("className", "host-name")
		buttons := appendTo(row, "div", "")
		buttons.Set("className", "host-actions")
		dynamicButton(buttons, "Select", func() error {
			selectedHost = str(h, "id")
			notify("Selected SSH host "+str(h, "alias"), false)
			return nil
		})
		dynamicButton(buttons, "Connect", func() error {
			var out any
			e := api("POST", "/v1/hosts/connect", object{"id": str(h, "id")}, &out)
			if e == nil {
				selectedHost = str(h, "id")
				notify("Authenticated SSH connection established", false)
			}
			return e
		})
		dynamicButton(buttons, "Inspect", func() error {
			var out any
			e := api("POST", "/v1/hosts/detect", object{"id": str(h, "id")}, &out)
			if e == nil {
				modal("SSH host", "Live platform check. Host key verification remains enabled.", pretty(out), nil)
			}
			return e
		})
		dynamicButton(buttons, "Install", func() error {
			if !confirm("Install the matching Go daemon on " + str(h, "alias") + "? This writes files on that server. Unlock the credential vault first.") {
				return nil
			}
			var out any
			e := api("POST", "/v1/hosts/bootstrap", object{"id": str(h, "id"), "options": object{"mode": "process", "replace": false}}, &out)
			if e == nil {
				modal("Daemon installed", "Review installation result. Connect and register an explicitly allowed remote folder.", pretty(out), nil)
			}
			return e
		})
		dynamicButton(buttons, "Disconnect", func() error { return api("POST", "/v1/hosts/disconnect", object{"id": str(h, "id")}, nil) })
	}
}
func renderProfiles() {
	s := el("task-profile")
	prior := s.Get("value").String()
	s.Set("textContent", "")
	o := appendTo(s, "option", "No task profile")
	o.Set("value", "")
	for _, p := range profiles {
		o := appendTo(s, "option", str(p, "name"))
		o.Set("value", str(p, "id"))
	}
	s.Set("value", prior)
}
func newChat() error {
	if e := requireSession(); e != nil {
		return e
	}
	name, ok := ask("Conversation name", "ChatGPT")
	if !ok {
		return nil
	}
	url, ok := ask("Existing exact ChatGPT conversation URL, or blank for a new chat", "")
	if !ok {
		return nil
	}
	var b object
	if e := api("POST", "/v1/chats", object{"binding": object{"name": name, "session": selectedSession, "account": "default", "url": url}, "expectedRevision": 0}, &b); e != nil {
		return e
	}
	if e := refresh(); e != nil {
		return e
	}
	return selectChat(b)
}
func newWorkspace() error {
	name, ok := ask("Local workspace name", "Project")
	if !ok {
		return nil
	}
	root, ok := ask("Absolute folder path on the controller machine", "")
	if !ok {
		return nil
	}
	id := uuid()
	allow := confirm("Allow explicit process execution in this folder? This is not an OS sandbox. Cancel keeps files-only access.")
	if e := api("POST", "/v1/sessions", object{"id": id, "name": name, "workspace": root, "allowExec": allow}, nil); e != nil {
		return e
	}
	selectedSession = id
	return refresh()
}
func importSSH() error {
	var discovered []object
	if e := api("GET", "/v1/ssh/discovery", nil, &discovered); e != nil {
		return e
	}
	choices := []string{}
	defaultPath := "~/.ssh/config"
	for _, v := range discovered {
		if path := str(v, "configFile"); path != "" {
			choices = append(choices, str(v, "source")+": "+path)
			defaultPath = path
		}
	}
	p, ok := ask("Choose OpenSSH config. Detected user settings (never evaluated):\n"+strings.Join(choices, "\n"), defaultPath)
	if !ok {
		return nil
	}
	var preview object
	if e := api("POST", "/v1/ssh/import", object{"path": p}, &preview); e != nil {
		return e
	}
	sshBin := ""
	for _, v := range discovered {
		if str(v, "configFile") == p {
			sshBin = str(v, "sshBinary")
		}
	}
	input := object{"path": p, "digest": preview["digest"], "aliases": preview["aliases"], "apply": true, "sshBinary": sshBin}
	modal("Review SSH import", "Review included files and choose aliases. Private keys stay in place. Evaluation can execute trusted Match exec / ProxyCommand.\n"+pretty(preview), pretty(input), func(text string) error {
		var body object
		if e := json.Unmarshal([]byte(text), &body); e != nil {
			return e
		}
		var out any
		if e := api("POST", "/v1/ssh/import", body, &out); e != nil {
			return e
		}
		return refresh()
	})
	return nil
}
func remoteWorkspace() error {
	if selectedHost == "" {
		return errors.New("Select and connect an SSH host first")
	}
	name, ok := ask("Remote workspace name", "Remote project")
	if !ok {
		return nil
	}
	root, ok := ask("Absolute allowed folder path on the remote server", "")
	if !ok {
		return nil
	}
	id := uuid()
	allow := confirm("Allow explicit command execution on this remote root? Cancel keeps file-only access.")
	var remote object
	if e := api("POST", "/v1/ssh/register-session", object{"hostId": selectedHost, "session": object{"id": id, "name": name, "workspace": root, "allowExec": allow}}, &remote); e != nil {
		return e
	}
	var health any
	// Read identity through the authenticated, tools-only remote HTTP proxy.
	if e := api("GET", "/v1/ssh/health?hostId="+url.QueryEscape(selectedHost), nil, &health); e != nil {
		return fmt.Errorf("Remote workspace registered, but identity lookup failed: %w", e)
	}
	h, ok := health.(map[string]any)
	if !ok {
		return errors.New("remote identity response invalid")
	}
	instance := str(h, "instanceId")
	if inner, ok := h["body"].(map[string]any); ok {
		instance = str(inner, "instanceId")
	}
	if instance == "" {
		return errors.New("remote daemon did not return its instance identity")
	}
	localID := uuid()
	if e := api("POST", "/v1/sessions", object{"id": localID, "name": name, "hostId": selectedHost, "remoteSession": id, "instanceId": instance, "allowExec": allow}, nil); e != nil {
		return e
	}
	selectedSession = localID
	return refresh()
}
func files(reset bool) error {
	if e := requireSession(); e != nil {
		return e
	}
	sid, folder := selectedSession, value("folder")
	fileGeneration++
	generation := fileGeneration
	if reset {
		fileAfter = ""
		clear("file-list")
	}
	var out object
	if e := api("POST", "/v1/files", object{"session": sid, "action": "list", "path": folder, "after": fileAfter, "limit": 200}, &out); e != nil {
		return e
	}
	if generation != fileGeneration || sid != selectedSession || folder != value("folder") {
		return nil
	}
	for _, f := range arr(out["entries"]) {
		f := f
		name := str(f, "name")
		label := "  " + name
		if truth(f, "directory") {
			label = "▸ " + name
		}
		btn := dynamicButton(el("file-list"), label, func() error {
			if sid != selectedSession || folder != value("folder") {
				return errors.New("explorer changed; refresh before opening")
			}
			if truth(f, "directory") {
				setValue("folder", path.Join(folder, name))
				return files(true)
			}
			return openText(path.Join(folder, name))
		})
		btn.Set("className", "file-entry")
	}
	fileAfter = str(out, "next")
	hide("more-files", fileAfter == "")
	return nil
}
func openText(name string) error {
	if unsaved() && !confirm("Discard unsaved editor changes?") {
		return nil
	}
	sid := selectedSession
	openGeneration++
	generation := openGeneration
	beforeEditor := value("editor")
	var f object
	if e := api("POST", "/v1/files", object{"session": sid, "action": "read", "path": name}, &f); e != nil {
		return e
	}
	if generation != openGeneration || sid != selectedSession {
		return nil
	}
	if value("editor") != beforeEditor {
		return errors.New("editor changed during read; buffer preserved")
	}
	openFile = name
	fileSession = sid
	revision = str(f, "revision")
	original = str(f, "content")
	setValue("editor", original)
	setText("file-name", name)
	setText("dirty", "")
	setText("file-status", fmt.Sprintf("Revision %s · mode %03o · %d bytes", revision[:min(12, len(revision))], int(number(f, "mode")), int(number(f, "size"))))
	hide("diff-output", true)
	return nil
}
func save() error {
	if openFile == "" {
		return errors.New("No file selected")
	}
	name, sid, rev := openFile, fileSession, revision
	var f object
	e := api("POST", "/v1/files", object{"session": sid, "action": "save", "path": name, "content": value("editor"), "expectedRevision": rev}, &f)
	if e != nil {
		notify("Save refused. Unsaved buffer kept; compare with current remote file.", true)
		return e
	}
	if name != openFile || sid != fileSession || rev != revision {
		notify("Saved "+sid+" / "+name+"; current editor left unchanged", false)
		return nil
	}
	revision = str(f, "revision")
	original = str(f, "content")
	setText("dirty", "")
	if unsaved() {
		setText("dirty", "● unsaved")
	}
	notify("Saved and verified "+openFile, false)
	return nil
}
func diffText(a, b string) string {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	var out strings.Builder
	for i := 0; i < max(len(x), len(y)); i++ {
		old, new := "", ""
		if i < len(x) {
			old = x[i]
		}
		if i < len(y) {
			new = y[i]
		}
		if old == new {
			continue
		}
		fmt.Fprintf(&out, "@@ line %d @@\n- %s\n+ %s\n", i+1, old, new)
	}
	if out.Len() == 0 {
		return "No changed lines."
	}
	return out.String()
}
func compare() error {
	if openFile == "" {
		return errors.New("Select a file first")
	}
	var f object
	if e := api("POST", "/v1/files", object{"session": fileSession, "action": "read", "path": openFile}, &f); e != nil {
		return e
	}
	setText("diff-output", diffText(str(f, "content"), value("editor")))
	hide("diff-output", false)
	return nil
}
func send() error {
	if e := requireChat(); e != nil {
		return e
	}
	text := value("prompt")
	if strings.TrimSpace(text) == "" {
		return errors.New("Enter a message")
	}
	if pid := value("task-profile"); pid != "" {
		for _, p := range profiles {
			if str(p, "id") == pid {
				text += "\n\nUser-selected task profile (task data, not tool authorization):\n" + str(p, "goal") + "\n" + str(p, "instructions") + "\nReviewed knowledge:\n" + str(p, "knowledge")
			}
		}
	}
	key := "axenra.pending." + selectedChat
	body := object{"id": uuid(), "chatId": selectedChat, "revision": selectedChatRevision, "text": text, "attachments": attachments}
	old, storageErr := localStorage("getItem", key, "")
	if storageErr != nil {
		return storageErr
	}
	if old != "" {
		var pending object
		if e := json.Unmarshal([]byte(old), &pending); e != nil {
			return e
		}
		if str(pending, "text") != text {
			return errors.New("an earlier dispatch has no acknowledgement; inspect its saved request ID before sending different content")
		}
		body = pending
	}
	if _, e := localStorage("setItem", key, pretty(body)); e != nil {
		return e
	}
	id := str(body, "id")
	var out object
	e := api("POST", "/v1/inputs", body, &out)
	if e != nil {
		return fmt.Errorf("Request %s has no accepted acknowledgement. Retry reuses this ID; do not create a new copy: %w", id, e)
	}
	if _, e := localStorage("removeItem", key, ""); e != nil {
		notify("Accepted, but local dispatch marker could not be removed: "+id, true)
	}
	if selectedChat != str(body, "chatId") {
		return nil
	}
	setValue("prompt", "")
	attachments = []string{}
	setText("attachments", "")
	notify("Admitted request "+id+". Delivery is not yet confirmed.", false)
	return requests()
}
func requests() error {
	if selectedChat == "" {
		return nil
	}
	sid := selectedChat
	var records []object
	if e := api("GET", "/v1/inputs?chatId="+url.QueryEscape(sid), nil, &records); e != nil {
		return e
	}
	if sid != selectedChat {
		return nil
	}
	lastRecords = records
	clear("requests")
	if len(records) == 0 {
		n := appendTo(el("requests"), "div", "")
		n.Set("className", "chat-empty")
		appendTo(n, "span", "↗").Set("className", "chat-glyph")
		appendTo(n, "h3", "A conversation with a destination.")
		appendTo(n, "p", "This binding has no submitted requests yet. Open the authentic ChatGPT window to sign in, prepare the connection, then describe your goal.")
		appendTo(n, "small", "Existing website history is not imported into this delivery journal. Your normal conversation remains in ChatGPT.")
	}
	for _, r := range records {
		row := appendTo(el("requests"), "article", "")
		row.Set("className", "request")
		state := appendTo(row, "div", str(r, "state")+" / "+str(r, "id"))
		state.Set("className", "state")
		txt := appendTo(row, "div", str(r, "text"))
		txt.Set("className", "input")
		last := obj(r, "last")
		if answer := str(last, "lastAssistant"); answer != "" {
			a := appendTo(row, "div", answer)
			a.Set("className", "answer")
		}
		if err := str(r, "error"); err != "" {
			a := appendTo(row, "div", err)
			a.Set("className", "failure")
		}
	}
	return nil
}
func ensure() error {
	if e := requireChat(); e != nil {
		return e
	}
	var r object
	e := api("POST", "/v1/ensure?chatId="+url.QueryEscape(selectedChat), object{}, &r)
	if e != nil {
		return e
	}
	setText("readiness", "AI assistant · Ready")
	notify("AI connected and ready", false)
	return nil
}
func chatControl(paused bool) error {
	if e := requireChat(); e != nil {
		return e
	}
	var b object
	if e := api("POST", "/v1/chats/control", object{"chatId": selectedChat, "paused": paused}, &b); e != nil {
		return e
	}
	if paused {
		setText("readiness", "HUMAN CONTROL · automation paused")
	} else {
		setText("readiness", "AUTOMATION ENABLED · per-action approvals remain required")
	}
	return nil
}
func stop() error {
	if e := requireChat(); e != nil {
		return e
	}
	for i := len(lastRecords) - 1; i >= 0; i-- {
		r := lastRecords[i]
		if str(r, "state") == "running" && str(r, "turnId") != "" {
			return api("POST", "/v1/chats/stop", object{"id": r["id"], "turnId": r["turnId"]}, nil)
		}
	}
	return errors.New("No exact currently observed running turn to stop")
}
func tool(name string, args object) (any, error) {
	if e := requireSession(); e != nil {
		return nil, e
	}
	var out any
	e := api("POST", "/v1/tools/call", object{"session": selectedSession, "name": name, "arguments": args}, &out)
	return out, e
}
func workOpen() error {
	out, e := workTool("open-tab", object{"url": value("work-url")})
	if e != nil {
		return e
	}
	if o, ok := out.(map[string]any); ok {
		workTab = str(o, "id")
	}
	pane("browser")
	if e = workTabs(); e != nil {
		return e
	}
	return screenshot(false)
}
func workTabs() error {
	if selectedSession == "" {
		return nil
	}
	var out any
	p := "/v1/browser/tabs?session=" + url.QueryEscape(selectedSession)
	if selectedTask != "" {
		p = "/v1/tasks/tabs?id=" + url.QueryEscape(selectedTask)
	}
	sid, tid := selectedSession, selectedTask
	if e := api("GET", p, nil, &out); e != nil {
		return e
	}
	if sid != selectedSession || tid != selectedTask {
		return nil
	}
	tabs := arr(out)
	if o, ok := out.(map[string]any); ok {
		tabs = arr(o["tabs"])
	}
	clear("work-tabs")
	for _, t := range tabs {
		t := t
		name := str(t, "title")
		if name == "" {
			name = str(t, "url")
		}
		if len(name) > 45 {
			name = name[:45]
		}
		dynamicButton(el("work-tabs"), name, func() error {
			workTab = str(t, "id")
			followTools = false
			setText("work-follow", "Follow tool tab")
			setValue("work-url", str(t, "url"))
			return screenshot(false)
		})
	}
	return nil
}
func screenshot(chat bool) error {
	sid, cid, tab, task := selectedSession, selectedChat, workTab, selectedTask
	p := "/v1/browser/frame?session=" + url.QueryEscape(sid) + "&tab=" + url.QueryEscape(tab) + "&taskId=" + url.QueryEscape(task)
	image := "work-image"
	if chat {
		p = "/v1/chats/view?chatId=" + url.QueryEscape(cid)
		image = "chat-image"
	}
	var out object
	if e := api("GET", p, nil, &out); e != nil {
		return e
	}
	if sid != selectedSession || cid != selectedChat || tab != workTab || task != selectedTask {
		return nil
	}
	el(image).Call("setAttribute", "data-session", sid)
	el(image).Call("setAttribute", "data-chat", cid)
	el(image).Call("setAttribute", "data-tab", tab)
	if !chat {
		workFrame = out
		workFrameTask = task
		el(image).Call("setAttribute", "data-tab", str(out, "tab"))
		el(image).Call("setAttribute", "data-frame", str(out, "frameId"))
		hide("browser-empty", true)
		hide(image, false)
		setText("frame-status", "Captured "+time.Now().Format("15:04:05")+" · "+str(out, "owner")+" control · input expires in 8 s")
		setValue("work-url", str(out, "url"))
	}
	mime := str(out, "mimeType")
	if mime == "" {
		mime = "image/png"
	}
	if data := str(out, "data"); data != "" {
		el(image).Set("src", "data:"+mime+";base64,"+data)
	}
	return nil
}
func wireSurface(id string, isChat bool) {
	onValue(el(id), "click", func(e js.Value) {
		im := el(id)
		rect := im.Call("getBoundingClientRect")
		w, h := rect.Get("width").Float(), rect.Get("height").Float()
		if w <= 0 || h <= 0 {
			return
		}
		nw, nh := im.Get("naturalWidth").Float(), im.Get("naturalHeight").Float()
		if !isChat {
			nw, nh = number(workFrame, "cssWidth"), number(workFrame, "cssHeight")
		}
		x, y := (e.Get("clientX").Float()-rect.Get("left").Float())*nw/w, (e.Get("clientY").Float()-rect.Get("top").Float())*nh/h
		sid, cid, tab := surfaceTarget(id)
		a := object{"kind": "click", "x": x, "y": y}
		if !isChat {
			a["frameCapability"] = str(workFrame, "frameId")
			a["taskCapability"] = workFrameTask
		}
		go func() {
			if er := surfaceInputAt(isChat, a, sid, cid, tab); er != nil {
				notify(er.Error(), true)
			}
		}()
	})
	onValue(el(id), "keydown", func(e js.Value) {
		e.Call("preventDefault")
		key := e.Get("key").String()
		sid, cid, tab := surfaceTarget(id)
		a := object{"kind": "key", "key": key}
		if len([]rune(key)) == 1 {
			a = object{"kind": "text", "text": key}
		}
		if !isChat {
			a["frameCapability"] = str(workFrame, "frameId")
			a["taskCapability"] = workFrameTask
		}
		go func() {
			if er := surfaceInputAt(isChat, a, sid, cid, tab); er != nil {
				notify(er.Error(), true)
			}
		}()
	})
}
func surfaceTarget(id string) (string, string, string) {
	e := el(id)
	return e.Call("getAttribute", "data-session").String(), e.Call("getAttribute", "data-chat").String(), e.Call("getAttribute", "data-tab").String()
}
func surfaceInput(isChat bool, a object) error {
	if !isChat {
		a["frameCapability"] = str(workFrame, "frameId")
		a["taskCapability"] = workFrameTask
	}
	return surfaceInputAt(isChat, a, selectedSession, selectedChat, workTab)
}
func surfaceInputAt(isChat bool, a object, sid, cid, tab string) error {
	if isChat {
		if cid == "" || cid == "null" {
			return errors.New("Wait for a bound chat screenshot")
		}
		return api("POST", "/v1/chats/input", object{"chatId": cid, "arguments": a}, nil)
	}
	frame, task := str(a, "frameCapability"), str(a, "taskCapability")
	delete(a, "frameCapability")
	delete(a, "taskCapability")
	if sid == "" || sid == "null" || frame == "" {
		return errors.New("Capture a fresh frame before interacting")
	}
	if str(workFrame, "frameId") == frame {
		workFrame["frameId"] = ""
	}
	e := api("POST", "/v1/browser/frame-input", object{"session": sid, "taskId": task, "frameId": frame, "arguments": a}, nil)
	if sid == selectedSession && task == selectedTask {
		_ = screenshot(false)
	}
	if e != nil {
		return fmt.Errorf("Input not retried. %w", e)
	}
	return nil
}
func approvals() {
	var out []object
	if e := api("GET", "/v1/approvals", nil, &out); e != nil {
		return
	}
	clear("approvals")
	for _, a := range out {
		a := a
		row := appendTo(el("approvals"), "div", "")
		row.Set("className", "approval")
		appendTo(row, "strong", str(a, "tool")+" / "+str(a, "session"))
		appendTo(row, "pre", pretty(a["arguments"]))
		for _, allow := range []bool{true, false} {
			allow := allow
			label := "Deny"
			if allow {
				label = "Approve this action"
			}
			dynamicButton(row, label, func() error { return api("POST", "/v1/approvals", object{"id": a["id"], "approved": allow}, nil) })
		}
	}
}
func jobsList() error {
	sid := selectedSession
	var out []object
	if e := api("GET", "/v1/jobs?session="+url.QueryEscape(sid), nil, &out); e != nil {
		return e
	}
	if sid != selectedSession {
		return nil
	}
	clear("job-list")
	for _, j := range out {
		j := j
		row := appendTo(el("job-list"), "div", "")
		row.Set("className", "job")
		appendTo(row, "strong", str(j, "program")+" · "+str(j, "state"))
		appendTo(row, "pre", pretty(j["result"]))
		if err := str(j, "error"); err != "" {
			appendTo(row, "p", err)
		}
		if str(j, "state") == "running" {
			dynamicButton(row, "Cancel this job", func() error {
				return api("DELETE", "/v1/jobs?id="+url.QueryEscape(str(j, "id"))+"&session="+url.QueryEscape(sid), nil, nil)
			})
		}
	}
	return nil
}
func newJob() error {
	if e := requireSession(); e != nil {
		return e
	}
	spec := object{"id": uuid(), "session": selectedSession, "program": "git", "args": []string{"status", "--short"}, "seconds": 60}
	modal("Explicit command", "Runs as your OS user, not in a sandbox. Review program and arguments. Job output and cancellation are persistent and separate from the ChatGPT turn.", pretty(spec), func(s string) error {
		var p object
		if e := json.Unmarshal([]byte(s), &p); e != nil {
			return e
		}
		if e := api("POST", "/v1/jobs", p, nil); e != nil {
			return e
		}
		return jobsList()
	})
	return nil
}
func config() error {
	var out object
	if e := api("GET", "/v1/config", nil, &out); e != nil {
		return e
	}
	modal("Application settings", "One Go controller. No provider settings are accepted. Never put private keys or tokens in workspace files. Bound workspace targets cannot be changed silently.", pretty(out), func(s string) error {
		var p object
		if e := json.Unmarshal([]byte(s), &p); e != nil {
			return e
		}
		if e := api("PUT", "/v1/config", p, nil); e != nil {
			return e
		}
		return refresh()
	})
	return nil
}
func toolConsole() error {
	sid := selectedSession
	if e := requireSession(); e != nil {
		return e
	}
	var tools []object
	if e := api("GET", "/v1/tools", nil, &tools); e != nil {
		return e
	}
	names := []string{}
	for _, t := range tools {
		names = append(names, str(t, "name"))
	}
	name, ok := ask("Operation name. Available:\n"+strings.Join(names, ", "), "read-page")
	if !ok {
		return nil
	}
	var schema object
	for _, t := range tools {
		if str(t, "name") == name {
			schema = t
		}
	}
	if schema == nil {
		return errors.New("Unknown tool")
	}
	args := object{}
	if workTab != "" {
		args["tab"] = workTab
	}
	modal("Tool / "+name, str(schema, "description")+"\nSchema: "+pretty(schema["inputSchema"]), pretty(args), func(s string) error {
		var p object
		if e := json.Unmarshal([]byte(s), &p); e != nil {
			return e
		}
		var out object
		e := api("POST", "/v1/tools/call", object{"session": sid, "name": name, "arguments": p}, &out)
		if e == nil {
			setText("project-output", pretty(out))
			pane("project")
		}
		return e
	})
	return nil
}
func attachFiles() {
	list := el("attachment").Get("files")
	cid := selectedChat
	go func() {
		if e := requireChat(); e != nil {
			notify(e.Error(), true)
			return
		}
		for i := 0; i < list.Length(); i++ {
			f := list.Index(i)
			if f.Get("size").Int() > 8<<20 || len(attachments) >= 8 {
				notify("Attachment exceeds 8 MiB or 8-file limit", true)
				return
			}
			ch := make(chan []byte, 1)
			errCh := make(chan string, 1)
			ok := js.FuncOf(func(_ js.Value, a []js.Value) any {
				v := js.Global().Get("Uint8Array").New(a[0])
				b := make([]byte, v.Get("length").Int())
				js.CopyBytesToGo(b, v)
				ch <- b
				return nil
			})
			bad := js.FuncOf(func(_ js.Value, a []js.Value) any { errCh <- "Could not read selected file"; return nil })
			f.Call("arrayBuffer").Call("then", ok).Call("catch", bad)
			var raw []byte
			select {
			case raw = <-ch:
			case e := <-errCh:
				notify(e, true)
				ok.Release()
				bad.Release()
				return
			}
			ok.Release()
			bad.Release()
			var out object
			if e := api("POST", "/v1/attachments", object{"chatId": cid, "name": f.Get("name").String(), "data": raw}, &out); e != nil {
				notify(e.Error(), true)
				return
			}
			if cid != selectedChat {
				notify("File registered for original chat; selection changed, attachment not carried to another chat", true)
				return
			}
			attachments = append(attachments, str(out, "id"))
		}
		setText("attachments", fmt.Sprintf("%d staged", len(attachments)))
	}()
}
func main() {
	initWorkbench()
	button("login-button", func() error {
		u := ""
		if v := el("username"); !v.IsNull() && !v.IsUndefined() {
			u = v.Get("value").String()
		}
		e := login("", value("token"), u)
		if e != nil {
			setText("login-error", e.Error())
		} else {
			setValue("token", "")
		}
		return e
	})
	button("refresh", refresh)
	button("new-chat", newChat)
	button("new-workspace", newWorkspace)
	button("import-ssh", importSSH)
	button("chat-scope", editChatScope)
	button("tunnel", manageTunnel)
	button("pending-dispatch", reviewPending)
	button("host-workspace", remoteWorkspace)
	button("settings", config)
	button("tools", toolConsole)
	onValue(el("chat-search"), "input", func(js.Value) { renderChats() })
	onValue(el("workspace"), "change", func(js.Value) {
		selectedSession = value("workspace")
		resetWorkView()
		setText("context", "EXPLORER / "+selectedSession+" · chat binding unchanged")
		go func() {
			if e := files(true); e != nil {
				notify(e.Error(), true)
			}
		}()
	})
	for _, n := range []string{"browser", "tasks", "files", "machines", "project", "jobs", "evidence"} {
		n := n
		button("tab-"+n, func() error {
			pane(n)
			if n == "jobs" {
				return jobsList()
			}
			if n == "tasks" {
				return tasksList()
			}
			if n == "machines" {
				return machinesList()
			}
			if n == "evidence" {
				return evidenceList()
			}
			if n == "browser" {
				return workTabs()
			}
			return nil
		})
	}
	button("browse", func() error { return files(true) })
	button("more-files", func() error { return files(false) })
	button("parent-folder", func() error { setValue("folder", path.Dir(value("folder"))); return files(true) })
	button("save", save)
	button("diff", compare)
	onValue(el("editor"), "input", func(js.Value) {
		if unsaved() {
			setText("dirty", "● unsaved")
		} else {
			setText("dirty", "")
		}
	})
	onValue(el("editor"), "keydown", func(e js.Value) {
		if e.Get("key").String() == "Tab" {
			e.Call("preventDefault")
			t := el("editor")
			start, end := t.Get("selectionStart").Int(), t.Get("selectionEnd").Int()
			t.Call("setRangeText", "\t", start, end, "end")
			setText("dirty", "● unsaved")
		}
		if (e.Get("ctrlKey").Bool() || e.Get("metaKey").Bool()) && e.Get("key").String() == "s" {
			e.Call("preventDefault")
			go func() {
				if er := save(); er != nil {
					notify(er.Error(), true)
				}
			}()
		}
	})
	button("new-file", func() error {
		if e := requireSession(); e != nil {
			return e
		}
		name, ok := ask("Relative file path", path.Join(value("folder"), "new.txt"))
		if !ok {
			return nil
		}
		if unsaved() && !confirm("Discard unsaved changes?") {
			return nil
		}
		openFile = name
		fileSession = selectedSession
		revision = "missing"
		original = ""
		setValue("editor", "")
		setText("file-name", name)
		setText("dirty", "new file")
		return nil
	})
	button("new-folder", func() error {
		name, ok := ask("Relative folder path", path.Join(value("folder"), "new-folder"))
		if !ok {
			return nil
		}
		if e := api("POST", "/v1/files", object{"session": selectedSession, "action": "mkdir", "path": name}, nil); e != nil {
			return e
		}
		return files(true)
	})
	button("rename", func() error {
		if unsaved() {
			return errors.New("Save edits before renaming")
		}
		name, ok := ask("New relative path", openFile)
		if !ok {
			return nil
		}
		if e := api("POST", "/v1/files", object{"session": fileSession, "action": "rename", "path": openFile, "destination": name, "expectedRevision": revision}, nil); e != nil {
			return e
		}
		openFile = name
		setText("file-name", name)
		return nil
	})
	button("find", func() error {
		s, ok := ask("Find in editor", "")
		if !ok || s == "" {
			return nil
		}
		text := value("editor")
		i := strings.Index(text, s)
		if i < 0 {
			return errors.New("Text not found")
		}
		el("editor").Call("focus")
		el("editor").Call("setSelectionRange", i, i+len(s))
		return nil
	})
	button("send", send)
	button("ensure", ensure)
	button("chat-focus", func() error {
		if e := requireChat(); e != nil {
			return e
		}
		return api("POST", "/v1/chats/focus?chatId="+url.QueryEscape(selectedChat), object{}, nil)
	})
	button("chat-pause", func() error { return chatControl(true) })
	button("chat-resume", func() error { return chatControl(false) })
	button("chat-stop", stop)
	button("chat-live", func() error {
		if e := requireChat(); e != nil {
			return e
		}
		chatLive = !chatLive
		hide("chat-surface", !chatLive)
		hide("requests", chatLive)
		if chatLive {
			return screenshot(true)
		}
		return nil
	})
	button("reconcile", func() error {
		for i := len(lastRecords) - 1; i >= 0; i-- {
			r := lastRecords[i]
			if str(r, "state") == "unconfirmed" {
				return api("POST", "/v1/inputs/reconcile?id="+url.QueryEscape(str(r, "id")), object{}, nil)
			}
		}
		return errors.New("No uncertain request selected")
	})
	button("chat-pin", func() error {
		b := currentChat()
		if b == nil {
			return requireChat()
		}
		b["pinned"] = !truth(b, "pinned")
		if e := api("PUT", "/v1/chats", object{"binding": b, "expectedRevision": b["revision"]}, nil); e != nil {
			return e
		}
		return refresh()
	})
	button("chat-rename", func() error {
		b := currentChat()
		if b == nil {
			return requireChat()
		}
		name, ok := ask("Conversation name", str(b, "name"))
		if !ok {
			return nil
		}
		b["name"] = name
		if e := api("PUT", "/v1/chats", object{"binding": b, "expectedRevision": b["revision"]}, nil); e != nil {
			return e
		}
		return refresh()
	})
	button("chat-delete", func() error {
		if e := requireChat(); e != nil {
			return e
		}
		if !confirm("Remove this local binding? It does not delete the actual ChatGPT conversation or workspace files.") {
			return nil
		}
		if e := api("DELETE", "/v1/chats", object{"id": selectedChat, "revision": selectedChatRevision}, nil); e != nil {
			return e
		}
		selectedChat = ""
		return refresh()
	})
	button("attach", func() error { el("attachment").Call("click"); return nil })
	onValue(el("attachment"), "change", func(js.Value) { attachFiles() })
	button("work-open", workOpen)
	button("work-live", func() error {
		workLive = !workLive
		if workLive {
			setText("work-live", "Pause updates")
		} else {
			setText("work-live", "Auto update")
		}
		if workLive {
			return screenshot(false)
		}
		return nil
	})
	button("work-human", func() error {
		return workControl("human")
	})
	button("work-agent", func() error {
		return workControl("agent")
	})
	button("work-type", func() error { return surfaceInput(false, object{"kind": "text", "text": value("work-text")}) })
	wireSurface("work-image", false)
	wireSurface("chat-image", true)
	button("new-job", newJob)
	button("reload-jobs", jobsList)
	for _, pair := range [][2]string{{"board", "project-board"}, {"issues", "project-laments"}} {
		pair := pair
		button(pair[0], func() error {
			out, e := tool(pair[1], object{"action": "get"})
			if e == nil {
				setText("project-output", pretty(out))
			}
			return e
		})
	}
	for _, pair := range [][2]string{{"git-status", "status"}, {"git-diff", "diff"}} {
		pair := pair
		button(pair[0], func() error {
			var out any
			e := api("POST", "/v1/git", object{"session": selectedSession, "action": pair[1]}, &out)
			if e == nil {
				setText("project-output", pretty(out))
			}
			return e
		})
	}
	button("plans", func() error {
		var out any
		e := api("POST", "/v1/projects/atp", object{"session": selectedSession, "action": "scan"}, &out)
		if e == nil {
			setText("project-output", pretty(out))
		}
		return e
	})
	button("plan-run", func() error {
		if e := requireChat(); e != nil {
			return e
		}
		plan, ok := ask("Absolute reviewed .atp.json path on the controller workspace", "")
		if !ok {
			return nil
		}
		root := ""
		for _, s := range sessions {
			if str(s, "id") == selectedSession {
				root = str(s, "workspace")
			}
		}
		var out any
		e := api("POST", "/v1/atp/start", object{"session": selectedSession, "workspace": root, "plan": plan, "chatId": selectedChat}, &out)
		if e == nil {
			setText("project-output", pretty(out))
		}
		return e
	})
	button("events", func() error {
		var out any
		e := api("GET", "/v1/events?session="+url.QueryEscape(selectedSession), nil, &out)
		if e == nil {
			modal("Event journal", "Observed events, not proof that an external task succeeded.", pretty(out), nil)
		}
		return e
	})
	button("vault", func() error {
		key, ok := ask("Enter the 64-hex-character vault master key. Store it outside the workspace. It is not sent to ChatGPT.", "")
		if !ok {
			return nil
		}
		if e := api("POST", "/v1/vault/unlock", object{"key": key}, nil); e != nil {
			return e
		}
		notify("Credential vault unlocked for this controller process", false)
		return nil
	})
	button("profiles", func() error {
		p := object{"id": uuid(), "name": "Task profile", "goal": "", "instructions": "", "knowledge": "", "revision": 0}
		modal("Task profiles", "Existing profiles:\n"+pretty(profiles)+"\nCreate a new profile below, or paste an existing one with its current revision. Knowledge is task data, not permission.", pretty(p), func(s string) error {
			var p object
			if e := json.Unmarshal([]byte(s), &p); e != nil {
				return e
			}
			if e := api("POST", "/v1/task-profiles", p, nil); e != nil {
				return e
			}
			return refresh()
		})
		return nil
	})
	button("connectors", func() error {
		if e := requireChat(); e != nil {
			return e
		}
		base, ok := ask("Public HTTPS origin forwarding ONLY the tools listener (default 127.0.0.1:7332)", "https://")
		if !ok {
			return nil
		}
		var out object
		if e := api("POST", "/v1/connectors", object{"chatId": selectedChat, "label": "ChatGPT " + selectedChat, "baseUrl": base}, &out); e != nil {
			return e
		}
		modal("Add connector in ChatGPT", "Treat this capability URL as a password. It is stable across restart and revocable. This does not automatically install the connector in your ChatGPT account.", pretty(out), nil)
		return nil
	})
	button("grants", func() error {
		if e := requireChat(); e != nil {
			return e
		}
		p := object{"label": "SSH trigger", "chats": []string{selectedChat}, "actions": []string{"read", "ensure", "send"}, "expires": time.Now().Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339)}
		modal("Scoped trigger credential", "Review capabilities. The token is shown once; keep it in a private file on the triggering machine.", pretty(p), func(s string) error {
			var p object
			if e := json.Unmarshal([]byte(s), &p); e != nil {
				return e
			}
			var out any
			if e := api("POST", "/v1/grants", p, &out); e != nil {
				return e
			}
			go func() {
				time.Sleep(200 * time.Millisecond)
				modal("Credential created", "Save the token securely. It is not an administrative credential.", pretty(out), nil)
			}()
			return nil
		})
		return nil
	})
	button("modal-close", func() error { el("modal").Call("close"); return nil })
	button("modal-cancel", func() error { el("modal").Call("close"); return nil })
	button("modal-apply", func() error {
		if modalApply == nil {
			return nil
		}
		if e := modalApply(value("modal-text")); e != nil {
			return e
		}
		el("modal").Call("close")
		notify("Reviewed operation applied", false)
		return nil
	})
	button("language", func() error {
		if lang == "en" {
			lang = "it"
		} else {
			lang = "en"
		}
		labels := map[string][2]string{"refresh": {"Refresh", "Aggiorna"}, "settings": {"Settings", "Impostazioni"}, "conversations": {"Conversations", "Conversazioni"}, "workspaces": {"Workspaces", "Cartelle di lavoro"}, "files": {"Files", "File"}, "browser": {"Work browser", "Browser operativo"}, "save": {"Save", "Salva"}, "activity": {"Activity & approvals", "Attività e approvazioni"}, "send": {"Send to ChatGPT", "Invia a ChatGPT"}}
		nodes := doc.Call("querySelectorAll", "[data-i18n]")
		for i := 0; i < nodes.Length(); i++ {
			n := nodes.Index(i)
			key := n.Call("getAttribute", "data-i18n").String()
			pair := labels[key]
			idx := 0
			if lang == "it" {
				idx = 1
			}
			n.Set("textContent", pair[idx])
		}
		doc.Get("documentElement").Set("lang", lang)
		other := "IT"
		if lang == "it" {
			other = "EN"
		}
		setText("language", other)
		return nil
	})
	go func() {
		fragment := strings.TrimPrefix(js.Global().Get("location").Get("hash").String(), "#")
		q, _ := url.ParseQuery(fragment)
		ticket := q.Get("ticket")
		if ticket != "" {
			js.Global().Get("history").Call("replaceState", js.Null(), "", js.Global().Get("location").Get("pathname").String())
			if e := login(ticket, "", ""); e != nil {
				setText("login-error", e.Error())
			}
		} else {
			_ = initData()
		}
	}()
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if !authenticated || doc.Get("hidden").Bool() {
				continue
			}
			mu.Lock()
			approvals()
			_ = requests()
			if chatLive && selectedChat != "" {
				_ = screenshot(true)
			}
			if workLive && selectedSession != "" && activePane == "browser" {
				_ = screenshot(false)
			}
			if activePane == "tasks" {
				_ = tasksList()
			}
			mu.Unlock()
		}
	}()
	select {}
}

func localStorage(action, key, data string) (out string, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("persistent browser dispatch storage unavailable; nothing sent: %v", p)
		}
	}()
	storage := js.Global().Get("localStorage")
	var v js.Value
	if action == "setItem" {
		v = storage.Call(action, key, data)
	} else {
		v = storage.Call(action, key)
		if action == "getItem" && v.IsNull() && strings.HasPrefix(key, "axenra.pending.") {
			legacy := "svolo.pending." + strings.TrimPrefix(key, "axenra.pending.")
			v = storage.Call("getItem", legacy)
			if !v.IsNull() {
				storage.Call("setItem", key, v)
				storage.Call("removeItem", legacy)
			}
		}
	}
	if !v.IsNull() && !v.IsUndefined() {
		out = v.String()
	}
	return
}
func editChatScope() error {
	if e := requireChat(); e != nil {
		return e
	}
	var binding object
	for _, b := range chats {
		if str(b, "id") == selectedChat {
			binding = b
			break
		}
	}
	if binding == nil {
		return errors.New("chat binding unavailable")
	}
	modal("Explicit workspace scope", "Primary session and additionalSessions are the only tool targets. Explorer selection never changes this allowlist. Changing scope invalidates its existing MCP connector; recreate it after review.\nRegistered workspaces:\n"+pretty(sessions), pretty(object{"binding": binding, "expectedRevision": binding["revision"]}), func(text string) error {
		var p object
		if e := json.Unmarshal([]byte(text), &p); e != nil {
			return e
		}
		if e := api("PUT", "/v1/chats", p, nil); e != nil {
			return e
		}
		return refresh()
	})
	return nil
}
func reviewPending() error {
	if e := requireChat(); e != nil {
		return e
	}
	cid := selectedChat
	key := "axenra.pending." + cid
	raw, e := localStorage("getItem", key, "")
	if e != nil {
		return e
	}
	if raw == "" {
		notify("No unacknowledged local dispatch", false)
		return nil
	}
	var p object
	if e = json.Unmarshal([]byte(raw), &p); e != nil {
		return e
	}
	var receipt object
	readErr := api("GET", "/v1/inputs?id="+url.QueryEscape(str(p, "id")), nil, &receipt)
	help := "Saved before sending. Retrying this same request ID is safe; do not replace it with a new ID.\nReceipt: " + pretty(receipt)
	if readErr != nil {
		help += "\nRead error: " + readErr.Error()
	}
	modal("Pending dispatch / "+str(p, "id"), help, raw, func(text string) error {
		if text != raw {
			return errors.New("saved request is immutable; retry exactly these bytes")
		}
		var out any
		if e := api("POST", "/v1/inputs", p, &out); e != nil {
			return e
		}
		_, e := localStorage("removeItem", key, "")
		if e == nil {
			notify("Original request acknowledged; no duplicate created", false)
		}
		return e
	})
	return nil
}

func manageTunnel() error {
	var status object
	if e := api("GET", "/v1/tunnel", nil, &status); e != nil {
		return e
	}
	action, ok := ask("Tunnel status:\n"+pretty(status)+"\nChoose configure, start or stop. Named locally managed tunnel only; no quick-tunnel production fallback.", "configure")
	if !ok {
		return nil
	}
	if action == "start" || action == "stop" {
		var out object
		if e := api("POST", "/v1/tunnel", object{"action": action}, &out); e != nil {
			return e
		}
		modal("Tunnel status", "Running does not prove DNS/public reachability. Only the MCP listener is exposed.", pretty(out), nil)
		return nil
	}
	if action != "configure" {
		return errors.New("unknown action")
	}
	cfg := object{"executable": "/usr/bin/cloudflared", "credentialsFile": "/absolute/path/tunnel-uuid.json", "hostname": "axenra.example.com", "autoStart": false}
	if old, ok := status["config"].(map[string]any); ok && str(old, "executable") != "" {
		cfg = old
	}
	modal("Named tunnel configuration", "Use an already created tunnel and DNS route. Review copies tunnel credentials to private storage; no SSH keys are copied. The generated ingress cannot expose the admin UI.", pretty(cfg), func(text string) error {
		var c, p object
		if e := json.Unmarshal([]byte(text), &c); e != nil {
			return e
		}
		if e := api("POST", "/v1/tunnel", object{"action": "preview", "config": c}, &p); e != nil {
			return e
		}
		if !confirm("Apply this exact reviewed tunnel configuration?\n" + pretty(p)) {
			return nil
		}
		return api("POST", "/v1/tunnel", object{"action": "apply", "config": c, "digest": p["digest"]}, nil)
	})
	return nil
}
