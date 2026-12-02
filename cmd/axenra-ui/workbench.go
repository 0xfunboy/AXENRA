//go:build js && wasm

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"syscall/js"
)

var activePane = "browser"
var selectedTask, workFrameTask string
var workFrame = object{}
var taskRows []object
var followTools = true
var showArchivedTasks bool
var archivedAfter string

func resetWorkView() {
	selectedTask, workTab, workFrameTask = "", "", ""
	workFrame = object{}
	followTools = true
	hide("work-image", true)
	hide("browser-empty", false)
	setText("browser-task-label", "Work browser")
	setText("browser-context", "Workspace / "+selectedSession+" · observe without changing the tool target")
	setText("frame-status", "No frame captured")
	clear("work-tabs")
}
func taskGet(id string) (object, error) {
	var t object
	e := api("GET", "/v1/tasks?id="+url.QueryEscape(id), nil, &t)
	return t, e
}
func taskOperation(t object, action, name string, args object) (object, error) {
	key := "axenra.task-dispatch." + str(t, "id")
	pending, e := localStorage("getItem", key, "")
	if e != nil {
		return nil, e
	}
	if pending != "" {
		var p object
		if json.Unmarshal([]byte(pending), &p) != nil {
			return nil, errors.New("Unrecognized persisted operation; inspect task receipts before clearing storage")
		}
		current, ce := taskGet(str(t, "id"))
		if ce != nil {
			return nil, ce
		}
		terminal := false
		for _, r := range arr(current["receipts"]) {
			if str(r, "id") == str(p, "requestId") && str(r, "state") != "pending" {
				terminal = true
			}
		}
		if !terminal {
			return nil, errors.New("An earlier request has no terminal receipt. Inspect its outcome; do not resend with a new ID")
		}
		if !confirm("The previous request has a recorded outcome. Inspect Details before proceeding. Acknowledge that receipt and prepare a NEW operation?") {
			return nil, errors.New("No new request sent")
		}
		if _, e = localStorage("removeItem", key, ""); e != nil {
			return nil, e
		}
		t = current
	}
	// Check the displayed revision before persisting a new dispatch. A stale card
	// must refresh for review, not leave a never-admitted request in limbo.
	fresh, e := taskGet(str(t, "id"))
	if e != nil {
		return nil, e
	}
	if number(fresh, "revision") != number(t, "revision") {
		_ = tasksList()
		return nil, errors.New("Task changed since this action was displayed. Review the refreshed card and choose again; no new request was submitted")
	}
	p := object{"id": t["id"], "revision": t["revision"], "requestId": uuid(), "action": action, "tool": name, "arguments": args}
	if _, e = localStorage("setItem", key, pretty(p)); e != nil {
		return nil, e
	}
	var out object
	e = api("POST", "/v1/tasks/action", p, &out)
	if e == nil {
		_, _ = localStorage("removeItem", key, "")
	} else {
		notify("Request "+str(p, "requestId")+" retained. Inspect task receipts; it will not be resent automatically.", true)
	}
	return out, e
}
func workTool(name string, args object) (any, error) {
	if selectedTask == "" {
		if workTab != "" {
			args["tab"] = workTab
		}
		return tool(name, args)
	}
	t, e := taskGet(selectedTask)
	if e != nil {
		return nil, e
	}
	if str(t, "session") != selectedSession {
		return nil, errors.New("Task does not belong to the selected workspace")
	}
	if workTab != "" {
		args["tab"] = workTab
	}
	out, e := taskOperation(t, "call", name, args)
	if e != nil {
		return nil, e
	}
	return out["result"], nil
}
func workControl(owner string) error {
	if e := requireSession(); e != nil {
		return e
	}
	if owner == "agent" && !confirm("Allow ChatGPT tools on the selected parent workspace and this browser? Per-action approvals still apply.") {
		return nil
	}
	var e error
	if selectedTask != "" {
		if owner == "agent" {
			if e := api("POST", "/v1/control", object{"session": selectedSession, "owner": "agent"}, nil); e != nil {
				return e
			}
		}
		var t object
		t, e = taskGet(selectedTask)
		if e == nil {
			e = api("POST", "/v1/tasks/control", object{"id": selectedTask, "revision": t["revision"], "owner": owner}, nil)
		}
	} else {
		e = api("POST", "/v1/control", object{"session": selectedSession, "owner": owner}, nil)
	}
	workFrame = object{}
	if e == nil {
		setText("frame-status", owner+" control · recapture before input")
		_ = screenshot(false)
	}
	return e
}
func tasksList() error {
	sid := selectedSession
	var list []object
	p := "/v1/tasks?session=" + url.QueryEscape(sid)
	if showArchivedTasks {
		p += "&archived=1&after=" + url.QueryEscape(archivedAfter)
	}
	if e := api("GET", p, nil, &list); e != nil {
		return e
	}
	if sid != selectedSession {
		return nil
	}
	taskRows = list
	hide("more-archives", !showArchivedTasks || len(list) < 200)
	setText("task-count", strconv.Itoa(len(list)))
	clear("task-list")
	clear("task-summary")
	counts := map[string]int{}
	for _, t := range list {
		counts[str(t, "state")]++
	}
	for _, k := range []string{"queued", "active", "verified", "needs_review", "interrupted"} {
		m := appendTo(el("task-summary"), "div", "")
		m.Set("className", "metric")
		appendTo(m, "strong", strconv.Itoa(counts[k]))
		appendTo(m, "span", strings.ReplaceAll(k, "_", " "))
	}
	if len(list) == 0 {
		n := appendTo(el("task-list"), "div", "")
		n.Set("className", "empty-state")
		appendTo(n, "h2", "A task is more than a tab.")
		appendTo(n, "p", "Create a bounded browser context with explicit checks. Execution and verified outcomes are recorded separately.")
		dynamicButton(n, "Create a browser task", showTaskDialog)
		return nil
	}
	for _, t := range list {
		t := t
		row := appendTo(el("task-list"), "article", "")
		row.Set("className", "task-card")
		row.Call("setAttribute", "data-state", str(t, "state"))
		top := appendTo(row, "div", "")
		top.Set("className", "card-heading")
		appendTo(top, "h3", str(t, "title"))
		badge := appendTo(top, "span", strings.ReplaceAll(str(t, "state"), "_", " "))
		badge.Set("className", "badge state-"+str(t, "state"))
		appendTo(row, "p", str(t, "url"))
		appendTo(row, "small", str(t, "session")+" · revision "+strconv.Itoa(int(number(t, "revision")))+" · "+strconv.Itoa(len(arr(t["checks"])))+" explicit checks")
		actions := appendTo(row, "div", "")
		actions.Set("className", "card-actions")
		state := str(t, "state")
		if state == "queued" {
			dynamicButton(actions, "Open isolated task", func() error {
				_, e := taskOperation(t, "open", "", nil)
				if e == nil {
					e = observeTask(str(t, "id"))
				}
				_ = tasksList()
				return e
			})
		}
		if state != "queued" && state != "closed" && state != "interrupted" {
			dynamicButton(actions, "Observe", func() error { return observeTask(str(t, "id")) })
			if len(arr(t["checks"])) > 0 {
				dynamicButton(actions, "Verify checks", func() error { _, e := taskOperation(t, "verify", "", nil); _ = tasksList(); return e })
			}
		}
		dynamicButton(actions, "Recover dispatch", func() error { return recoverTaskDispatch(str(t, "id")) })
		dynamicButton(actions, "Details & receipts", func() error {
			fresh, e := taskGet(str(t, "id"))
			if e == nil {
				modal("Task evidence and operation receipts", "Verified means these explicit checks passed at the recorded time. It does not prove the external business objective succeeded. Unknown outcomes are not replayed.", pretty(fresh), nil)
			}
			return e
		})
		if state == "closed" && !truth(t, "archived") {
			dynamicButton(actions, "Archive", func() error {
				if e := api("POST", "/v1/tasks/archive", object{"id": t["id"], "revision": t["revision"]}, nil); e != nil {
					return e
				}
				return tasksList()
			})
		}
		if state != "closed" {
			dynamicButton(actions, "Close", func() error {
				if !confirm("Close only this isolated task browser? Receipts and evidence remain in the registry.") {
					return nil
				}
				_, e := taskOperation(t, "close", "", nil)
				if str(t, "id") == selectedTask {
					resetWorkView()
				}
				_ = tasksList()
				return e
			})
		}
	}
	return nil
}
func observeTask(id string) error {
	t, e := taskGet(id)
	if e != nil {
		return e
	}
	selectedSession = str(t, "session")
	selectedTask = id
	workTab = str(t, "tab")
	workFrame = object{}
	followTools = false
	setValue("workspace", selectedSession)
	setText("browser-task-label", str(t, "title"))
	setText("browser-context", "Isolated task / "+id+" · parent "+selectedSession)
	setValue("work-url", str(t, "url"))
	pane("browser")
	if e = workTabs(); e != nil {
		return e
	}
	return screenshot(false)
}
func showTaskDialog() error {
	if e := requireSession(); e != nil {
		return e
	}
	setText("task-error", "")
	setText("task-parent", selectedSession)
	el("task-dialog").Call("setAttribute", "data-session", selectedSession)
	setValue("task-title-input", "")
	setValue("task-check-value", "")
	setValue("task-check-target", "")
	el("task-dialog").Call("showModal")
	el("task-title-input").Call("focus")
	return nil
}
func createTask() (err error) {
	setText("task-error", "")
	defer func() {
		if err != nil {
			setText("task-error", err.Error())
		}
	}()
	if !el("task-form").Call("reportValidity").Bool() {
		return nil
	}
	sid := el("task-dialog").Call("getAttribute", "data-session").String()
	checks := []object{}
	kind := value("task-check-kind")
	if kind != "" {
		c := object{"kind": kind, "expected": value("task-check-value"), "target": value("task-check-target")}
		checks = append(checks, c)
	}
	var out object
	if e := api("POST", "/v1/tasks", object{"id": uuid(), "session": sid, "title": strings.TrimSpace(value("task-title-input")), "url": value("task-url-input"), "checks": checks}, &out); e != nil {
		return e
	}
	el("task-dialog").Call("close")
	pane("tasks")
	return tasksList()
}
func evidenceList() error {
	if e := requireSession(); e != nil {
		return e
	}
	sid, tid := selectedSession, selectedTask
	scope := sid
	if tid != "" {
		t, e := taskGet(tid)
		if e != nil {
			return e
		}
		scope = str(t, "browserSession")
	}
	var list []object
	if e := api("GET", "/v1/artifacts?session="+url.QueryEscape(scope), nil, &list); e != nil {
		return e
	}
	if sid != selectedSession || tid != selectedTask {
		return nil
	}
	clear("evidence-list")
	if len(list) == 0 {
		n := appendTo(el("evidence-list"), "div", "")
		n.Set("className", "empty-state")
		appendTo(n, "h2", "Evidence, not assumptions.")
		appendTo(n, "p", "Saved screenshots and completed downloads appear here. Retrieval verifies the recorded file hash before returning bytes.")
		return nil
	}
	for _, a := range list {
		a := a
		n := appendTo(el("evidence-list"), "article", "")
		n.Set("className", "evidence-card")
		appendTo(n, "h3", str(a, "name"))
		appendTo(n, "p", str(a, "kind")+" · "+fmt.Sprintf("%.0f bytes", number(a, "size")))
		appendTo(n, "code", str(a, "sha256"))
		appendTo(n, "small", str(a, "created"))
		link := appendTo(n, "a", "Verify & download")
		link.Set("className", "button-link")
		link.Set("href", "/v1/artifact?session="+url.QueryEscape(scope)+"&id="+url.QueryEscape(str(a, "id")))
		link.Set("download", str(a, "name"))
	}
	return nil
}
func initWorkbench() {
	button("mcp-surface", func() error {
		var status object
		if e := api("GET", "/v1/mcp-surface", nil, &status); e != nil {
			return e
		}
		modal("MCP tool surface", "Full preserves the original direct tools. Compact publishes browser-operation plus browser-schema instead of direct browser primitives. Both discovery and dispatch enforce the same list. Changing mode disconnects existing MCP sessions; reconnect the ChatGPT connector afterwards. Current published base tools: "+fmt.Sprint(status["publishedBaseTools"]), pretty(object{"mode": status["mode"]}), func(text string) error {
			var input object
			if e := json.Unmarshal([]byte(text), &input); e != nil {
				return e
			}
			if e := api("PUT", "/v1/mcp-surface", input, nil); e != nil {
				return e
			}
			notify("Tool surface saved. Reinitialize the ChatGPT connector before sending tool-dependent work.", false)
			return nil
		})
		return nil
	})
	button("quick-task", showTaskDialog)
	button("empty-task", showTaskDialog)
	button("new-task", showTaskDialog)
	button("reload-tasks", tasksList)
	button("archived-tasks", func() error {
		showArchivedTasks = !showArchivedTasks
		archivedAfter = ""
		if showArchivedTasks {
			setText("archived-tasks", "Current tasks")
		} else {
			setText("archived-tasks", "Archived tasks")
		}
		return tasksList()
	})
	button("more-archives", func() error {
		if !showArchivedTasks || len(taskRows) == 0 {
			return errors.New("Open the archive first")
		}
		archivedAfter = str(taskRows[len(taskRows)-1], "id")
		return tasksList()
	})
	button("task-create", createTask)
	button("task-dialog-close", func() error { el("task-dialog").Call("close"); return nil })
	onValue(el("task-form"), "submit", func(e js.Value) {
		e.Call("preventDefault")
		go func() {
			if er := createTask(); er != nil {
				notify(er.Error(), true)
			}
		}()
	})
	button("reload-evidence", evidenceList)
	button("work-capture", func() error { return screenshot(false) })
	button("work-follow", func() error {
		followTools = true
		workTab = ""
		setText("work-follow", "Following tool tab")
		return screenshot(false)
	})
	button("work-use-tab", func() error {
		tab := str(workFrame, "tab")
		if tab == "" {
			return errors.New("Capture a tab first")
		}
		_, e := workTool("switch-tab", object{"query": tab, "tab": tab})
		return e
	})
	button("work-navigate", func() error {
		_, e := workTool("navigate", object{"url": value("work-url")})
		if e == nil {
			e = screenshot(false)
		}
		return e
	})
	onValue(el("work-url"), "keydown", func(e js.Value) {
		if e.Get("key").String() == "Enter" {
			e.Call("preventDefault")
			el("work-navigate").Call("click")
		}
	})
	button("work-reload", func() error {
		_, e := workTool("reload", object{})
		if e == nil {
			e = screenshot(false)
		}
		return e
	})
	for _, x := range []struct{ id, direction string }{{"work-back", "back"}, {"work-forward", "forward"}} {
		x := x
		button(x.id, func() error {
			_, e := workTool("tab-history", object{"direction": x.direction})
			if e == nil {
				e = screenshot(false)
			}
			return e
		})
	}
	button("work-close", func() error {
		if !confirm("Close the observed tab? This is not merely hiding the preview.") {
			return nil
		}
		tab := str(workFrame, "tab")
		if tab == "" {
			return errors.New("Capture the exact tab to close first")
		}
		_, e := workTool("close-tab", object{"tab": tab})
		workTab = ""
		workFrame = object{}
		hide("work-image", true)
		hide("browser-empty", false)
		_ = workTabs()
		return e
	})
	button("work-save-shot", func() error {
		out, e := workTool("screenshot", object{"save": true})
		if e == nil {
			summary := out
			if v, ok := out.(map[string]any); ok {
				summary = v["artifact"]
			}
			notify("Screenshot artifact recorded: "+pretty(summary), false)
		}
		return e
	})
	onValue(el("viewport-preset"), "change", func(js.Value) {
		parts := strings.Split(value("viewport-preset"), "x")
		if len(parts) != 2 {
			return
		}
		w, _ := strconv.Atoi(parts[0])
		h, _ := strconv.Atoi(parts[1])
		go func() {
			_, e := workTool("viewport", object{"width": w, "height": h})
			if e != nil {
				notify(e.Error(), true)
			} else {
				_ = screenshot(false)
			}
		}()
	})
	onValue(el("view-zoom"), "change", func(js.Value) {
		v := value("view-zoom")
		style := el("work-image").Get("style")
		if v == "fit" {
			style.Set("width", "auto")
			style.Set("maxWidth", "100%")
			style.Set("maxHeight", "100%")
		} else {
			n, _ := strconv.ParseFloat(v, 64)
			px := number(workFrame, "cssWidth") * n / 100
			style.Set("width", fmt.Sprintf("%.0fpx", px))
			style.Set("maxWidth", "none")
			style.Set("maxHeight", "none")
		}
	})
	button("global-hold", func() error {
		if !confirm("Pause this ChatGPT binding and revoke browser/desktop input for the selected workspace and all its task browsers? Already running OS jobs must be cancelled separately.") {
			return nil
		}
		var errs []string
		if selectedChat != "" {
			if e := chatControl(true); e != nil {
				errs = append(errs, e.Error())
			}
		}
		if selectedSession != "" {
			if e := api("POST", "/v1/control", object{"session": selectedSession, "owner": "human"}, nil); e != nil {
				errs = append(errs, e.Error())
			}
		}
		disconnectMachine()
		workFrame = object{}
		if len(errs) > 0 {
			return errors.New(strings.Join(errs, "; "))
		}
		notify("Automation paused. Browser authority revoked. Review independent OS jobs separately.", false)
		return nil
	})
	initMachineUI()
}

// Recovery never invents a replacement request identifier or silently repeats input.
func recoverTaskDispatch(id string) error {
	key := "axenra.task-dispatch." + id
	raw, e := localStorage("getItem", key, "")
	if e != nil {
		return e
	}
	if raw == "" {
		notify("No pending browser dispatch for this task.", false)
		return nil
	}
	var pending object
	if e = json.Unmarshal([]byte(raw), &pending); e != nil {
		return e
	}
	current, e := taskGet(id)
	if e != nil {
		return e
	}
	for _, r := range arr(current["receipts"]) {
		if str(r, "id") == str(pending, "requestId") {
			if str(r, "state") == "pending" {
				modal("Request already admitted", "This request is still pending. Inspect the browser or wait for reconciliation. No repeat will be sent.", pretty(r), nil)
				return nil
			}
			modal("Recorded dispatch outcome", "Read this terminal receipt, including any unconfirmed outcome. Apply acknowledges the receipt and removes only the local pending-dispatch marker. It does not rerun or undo the action.", pretty(r), func(string) error { _, e := localStorage("removeItem", key, ""); return e })
			return nil
		}
	}
	if number(current, "revision") > number(pending, "revision") {
		modal("Stale request was not admitted", "The registry has advanced past this request's expected revision and contains no receipt for its ID. That old request can no longer be admitted. Apply clears only its local dispatch marker; it sends no operation.", pretty(pending), func(string) error { _, e := localStorage("removeItem", key, ""); return e })
		return nil
	}
	modal("Review original dispatch", "No receipt is present yet. Apply explicitly retries THIS ORIGINAL request ID and expected revision. It may execute if the first attempt never arrived; otherwise the server returns its existing receipt. You cannot edit it here. Closing sends nothing.", pretty(pending), func(text string) error {
		var reviewed object
		if e := json.Unmarshal([]byte(text), &reviewed); e != nil {
			return e
		}
		if pretty(reviewed) != pretty(pending) {
			return errors.New("Recovery must use the exact stored request; edited input is refused")
		}
		var out object
		if e := api("POST", "/v1/tasks/action", pending, &out); e != nil {
			return e
		}
		receipt := obj(out, "receipt")
		if str(receipt, "state") == "pending" {
			return errors.New("Original request is admitted but still pending. Marker retained; wait and inspect the task")
		}
		_, e := localStorage("removeItem", key, "")
		if e == nil {
			e = tasksList()
		}
		return e
	})
	return nil
}
