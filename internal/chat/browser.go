package chat

import (
	"axenra.local/app/internal/browser"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Browser implements the browser boundary through AXENRA's existing Go CDP transport.
// DOM expressions execute inside the page; they are not a second application runtime.
type Browser struct {
	T          browser.Transport
	mu         sync.Mutex
	targets    map[string]string
	Origin     string
	TestOrigin bool
}

func NewBrowser(t browser.Transport) *Browser {
	return &Browser{T: t, targets: map[string]string{}, Origin: "https://chatgpt.com"}
}
func (b *Browser) account(v Binding) string { return "chat-account-" + v.Account }
func (b *Browser) allowed(raw string) bool {
	u, e := url.Parse(raw)
	if e != nil || u.User != nil {
		return false
	}
	if b.TestOrigin {
		if b.Origin == "null" {
			return raw == "about:blank"
		}
		return strings.HasPrefix(raw, b.Origin+"/")
	}
	return u.Scheme == "https" && u.Host == "chatgpt.com"
}
func (b *Browser) page(ctx context.Context, v Binding, create bool) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	sid := b.account(v)
	tabs, e := b.T.List(ctx, sid)
	if e != nil {
		return "", e
	}
	id := b.targets[v.ID]
	for _, t := range tabs {
		if t.ID == id {
			if !b.TestOrigin && v.URL != "" && v.URL != "https://chatgpt.com/" && t.URL != v.URL {
				return "", errors.New("bound conversation changed; inspect and explicitly rebind, no action sent")
			}
			return id, nil
		}
	}
	if v.URL != "" && v.URL != "https://chatgpt.com/" {
		found := ""
		for _, t := range tabs {
			if t.URL == v.URL {
				if found != "" {
					return "", errors.New("ambiguous duplicate conversation tabs")
				}
				found = t.ID
			}
		}
		if found != "" {
			b.targets[v.ID] = found
			return found, nil
		}
	}
	if !create {
		return "", errors.New("chat target missing; explicit ensure required")
	}
	targetURL := v.URL
	if targetURL == "" {
		targetURL = "https://chatgpt.com/"
	}
	if b.TestOrigin {
		targetURL = b.Origin + "/"
	}
	t, e := b.T.Create(ctx, sid, targetURL)
	if e != nil {
		return "", e
	}
	b.targets[v.ID] = t.ID
	return t.ID, nil
}
func (b *Browser) eval(ctx context.Context, v Binding, id, expr string, out any) error {
	// Every command is limited to a target owned by this private account transport.
	var r struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		Exception json.RawMessage `json:"exceptionDetails"`
	}
	if e := b.T.Call(ctx, b.account(v), id, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true}, &r); e != nil {
		return e
	}
	if len(r.Exception) > 0 {
		return errors.New("ChatGPT DOM adapter failed; inspect page manually")
	}
	if out != nil {
		if len(r.Result.Value) == 0 {
			return errors.New("page returned no value")
		}
		return json.Unmarshal(r.Result.Value, out)
	}
	return nil
}

const observeJS = `(()=>{` + domAdapter + `return observe()})()`

func (b *Browser) observe(ctx context.Context, v Binding, id string) (Snapshot, error) {
	var wire struct {
		Snapshot
		ProviderMessages []struct {
			ID       string `json:"id"`
			Role     string `json:"role"`
			Text     string `json:"text"`
			Status   string `json:"status"`
			Terminal bool   `json:"terminal"`
			Source   string `json:"source"`
		} `json:"providerMessages"`
		Alerts []string `json:"alerts"`
	}
	e := b.eval(ctx, v, id, observeJS, &wire)
	p := wire.Snapshot
	if len(wire.Alerts) > 0 {
		p.PageError = strings.Join(wire.Alerts, "; ")
	}
	for _, m := range wire.ProviderMessages {
		if m.ID == "" {
			continue
		}
		if m.Role == "user" && m.Text != "" {
			p.LastUserID = m.ID
			p.LastUser = m.Text
		}
		if m.Role == "assistant" {
			p.LastAssistantID = m.ID
			if m.Text != "" {
				p.LastAssistant = m.Text
			}
			p.TerminalEvidence = ""
			if m.Terminal && m.Status == "finished_successfully" {
				p.TerminalEvidence = m.Source
			}
		}
	}
	if e == nil && !b.TestOrigin && v.URL != "" && v.URL != "https://chatgpt.com/" && p.URL != v.URL {
		return p, errors.New("conversation URL changed; action refused")
	}
	if e == nil && !b.allowed(p.URL) {
		return p, errors.New("login or non-ChatGPT page active; controller will not type here")
	}
	return p, e
}
func (b *Browser) Ensure(ctx context.Context, v Binding) (Snapshot, error) {
	id, e := b.page(ctx, v, true)
	if e != nil {
		return Snapshot{}, e
	}
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	var p Snapshot
	for {
		p, e = b.observe(ctx, v, id)
		if e == nil && (p.Ready || p.LoginRequired || p.Challenge) {
			return p, nil
		}
		select {
		case <-ctx.Done():
			return p, ctx.Err()
		case <-deadline.C:
			if e != nil {
				return p, e
			}
			return p, nil
		case <-tick.C:
		}
	}
}
func (b *Browser) Observe(ctx context.Context, v Binding) (Snapshot, error) {
	id, e := b.page(ctx, v, false)
	if e != nil {
		return Snapshot{}, e
	}
	return b.observe(ctx, v, id)
}
func (b *Browser) Send(ctx context.Context, v Binding, text string, files []string) (Delivery, error) {
	id, e := b.page(ctx, v, false)
	if e != nil {
		return Delivery{}, e
	}
	p, e := b.observe(ctx, v, id)
	d := Delivery{Before: p}
	if e != nil {
		return d, e
	}
	if !p.Ready || p.Busy || p.Draft != "" || p.LoginRequired || p.Challenge || p.NativeApproval || p.Uploading || p.PageError != "" {
		return d, errors.New("composer not ready or nonempty; user draft preserved")
	}
	origin, _ := json.Marshal(b.Origin)
	expectedURL, _ := json.Marshal(p.URL)
	guard := `if(location.origin!==` + string(origin) + `||location.href!==` + string(expectedURL) + `)throw new Error('wrong conversation');`
	if len(files) > 0 {
		var doc struct {
			Root struct {
				NodeID int `json:"nodeId"`
			} `json:"root"`
		}
		if e = b.T.Call(ctx, b.account(v), id, "DOM.getDocument", map[string]any{}, &doc); e != nil {
			return d, e
		}
		var match struct {
			NodeIDs []int `json:"nodeIds"`
		}
		if e = b.T.Call(ctx, b.account(v), id, "DOM.querySelectorAll", map[string]any{"nodeId": doc.Root.NodeID, "selector": "input[type=file]"}, &match); e != nil {
			return d, e
		}
		if len(match.NodeIDs) != 1 {
			return d, errors.New("attachment input unavailable or ambiguous; use native chat upload")
		}
		if e = b.T.Call(ctx, b.account(v), id, "DOM.setFileInputFiles", map[string]any{"nodeId": match.NodeIDs[0], "files": files}, nil); e != nil {
			return d, e
		}
	}
	var focused bool
	e = b.eval(ctx, v, id, `(()=>{`+domAdapter+guard+`const e=composer();if(!e)throw new Error('composer ambiguous');e.focus();return document.activeElement===e})()`, &focused)
	if e != nil {
		return d, e
	}
	if !focused {
		return d, errors.New("composer not focused")
	}
	if e = b.T.Call(ctx, b.account(v), id, "Input.insertText", map[string]any{"text": text}, nil); e != nil {
		return d, e
	}
	// Verify exact content and enabled send, never synthetic Enter against arbitrary focus.
	ready := false
	for n := 0; n < 100; n++ {
		p, e = b.observe(ctx, v, id)
		if e != nil {
			return d, e
		}
		if p.Draft == text && p.SendAvailable && !p.Busy && !p.Uploading && !p.NativeApproval && p.PageError == "" {
			ready = true
			break
		}
		select {
		case <-ctx.Done():
			return d, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	if !ready {
		return d, errors.New("send control not ready; draft left for user inspection")
	}
	d.MayHaveSent = true
	var clicked bool
	expectedText, _ := json.Marshal(text)
	e = b.eval(ctx, v, id, `(()=>{`+domAdapter+guard+`if(draftOf(composer())!==`+string(expectedText)+`)throw new Error('draft changed');const a=sends();if(a.length!==1||observe().uploading||observe().nativeApproval)throw new Error('send ambiguous');a[0].click();return true})()`, &clicked)
	if e != nil {
		return d, e
	}
	if !clicked {
		return d, errors.New("send outcome unknown")
	}
	return d, nil
}
func (b *Browser) Stop(ctx context.Context, v Binding, want Snapshot) error {
	id, e := b.page(ctx, v, false)
	if e != nil {
		return e
	}
	p, e := b.observe(ctx, v, id)
	if e != nil {
		return e
	}
	if !p.Busy || p.LastAssistantID != want.LastAssistantID {
		return errors.New("turn changed")
	}
	turn, _ := json.Marshal(want.LastAssistantID)
	origin, _ := json.Marshal(b.Origin)
	expectedURL, _ := json.Marshal(p.URL)
	return b.eval(ctx, v, id, `(()=>{`+domAdapter+`if(location.origin!==`+string(origin)+`||location.href!==`+string(expectedURL)+`)throw new Error('origin');const p=observe();const a=p.providerMessages.filter(x=>x.role==='assistant').at(-1);if((a?.id||p.lastAssistantId)!==`+string(turn)+`)throw new Error('turn');const s=stops();if(s.length!==1)throw new Error('stop ambiguous');s[0].click();return true})()`, nil)
}
func (b *Browser) Focus(ctx context.Context, v Binding) error {
	id, e := b.page(ctx, v, true)
	if e != nil {
		return e
	}
	return b.T.Activate(ctx, b.account(v), id)
}
func (b *Browser) Screenshot(ctx context.Context, v Binding) (map[string]any, error) {
	id, e := b.page(ctx, v, false)
	if e != nil {
		return nil, e
	}
	var r map[string]any
	e = b.T.Call(ctx, b.account(v), id, "Page.captureScreenshot", map[string]any{"format": "jpeg", "quality": 70, "fromSurface": true}, &r)
	if e == nil {
		r["mimeType"] = "image/jpeg"
	}
	return r, e
}
func (b *Browser) Input(ctx context.Context, v Binding, a map[string]any) error {
	id, e := b.page(ctx, v, false)
	if e != nil {
		return e
	}
	kind, _ := a["kind"].(string)
	switch kind {
	case "text":
		text, _ := a["text"].(string)
		if len(text) > 100000 {
			return errors.New("input too large")
		}
		return b.T.Call(ctx, b.account(v), id, "Input.insertText", map[string]any{"text": text}, nil)
	case "click", "wheel":
		x, _ := a["x"].(float64)
		y, _ := a["y"].(float64)
		if x < 0 || y < 0 || x > 20000 || y > 20000 {
			return errors.New("invalid coordinates")
		}
		if kind == "wheel" {
			dy, _ := a["deltaY"].(float64)
			return b.T.Call(ctx, b.account(v), id, "Input.dispatchMouseEvent", map[string]any{"type": "mouseWheel", "x": x, "y": y, "deltaX": 0, "deltaY": dy}, nil)
		}
		for _, t := range []string{"mousePressed", "mouseReleased"} {
			if e = b.T.Call(ctx, b.account(v), id, "Input.dispatchMouseEvent", map[string]any{"type": t, "x": x, "y": y, "button": "left", "clickCount": 1}, nil); e != nil {
				return e
			}
		}
		return nil
	case "key":
		key, _ := a["key"].(string)
		if len(key) > 30 {
			return errors.New("invalid key")
		}
		codes := map[string]int{"Enter": 13, "Tab": 9, "Backspace": 8, "Delete": 46, "Escape": 27, "ArrowLeft": 37, "ArrowUp": 38, "ArrowRight": 39, "ArrowDown": 40, "Home": 36, "End": 35, "PageUp": 33, "PageDown": 34}
		code, ok := codes[key]
		if !ok {
			return errors.New("unsupported control key; printable text uses text input")
		}
		for _, t := range []string{"keyDown", "keyUp"} {
			if e = b.T.Call(ctx, b.account(v), id, "Input.dispatchKeyEvent", map[string]any{"type": t, "key": key, "windowsVirtualKeyCode": code, "nativeVirtualKeyCode": code}, nil); e != nil {
				return e
			}
		}
		return nil
	}
	return fmt.Errorf("unsupported human input %q", kind)
}
func (b *Browser) Close() error { return b.T.Close() }
