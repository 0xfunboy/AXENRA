package chat

import (
	"context"
	"encoding/json"
	"strings"

	"os"

	"axenra.local/app/internal/browser"
	"testing"
	"time"
)

func TestNativeBrowserChatBoundary(t *testing.T) {
	if os.Getenv("AXENRA_E2E") != "1" {
		t.Skip("set AXENRA_E2E=1 for real Chromium against a synthetic local chat fixture")
	}
	const html = `<!doctype html><html><head><title>Local conversation fixture, not ChatGPT</title></head><body><style>p{white-space:pre-wrap}</style><textarea id="prompt-textarea"></textarea><button data-testid="send-button">Send</button><div id="messages"></div><input type="file"><script>let n=0;document.querySelector('button').onclick=()=>{let text=document.querySelector('textarea').value;if(!text)return;n++;const user=document.createElement('p');user.setAttribute('data-message-author-role','user');user.setAttribute('data-message-id','u'+n);user.textContent=text;messages.append(user);const assistant=document.createElement('p');assistant.setAttribute('data-message-author-role','assistant');assistant.setAttribute('data-message-id','a'+n);assistant.textContent='Observed response';messages.append(assistant);document.querySelector('textarea').value='';};</script></body></html>`
	tr := browser.NewManaged(browser.ManagedOptions{Root: t.TempDir(), Headless: true, NoSandboxForTest: os.Getenv("AXENRA_TEST_NO_SANDBOX") == "1"})
	d := NewBrowser(tr)
	d.Origin = "null"
	d.TestOrigin = true
	defer d.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	v := Binding{ID: "chat", Account: "private", Session: "workspace", URL: "https://chatgpt.com/"}
	target, e := tr.Create(ctx, "chat-account-private", "about:blank")
	if e != nil {
		t.Fatal(e)
	}
	var tree struct {
		FrameTree struct {
			Frame struct {
				ID string `json:"id"`
			} `json:"frame"`
		} `json:"frameTree"`
	}
	if e = tr.Call(ctx, "chat-account-private", target.ID, "Page.getFrameTree", map[string]any{}, &tree); e != nil {
		t.Fatal(e)
	}
	if e = tr.Call(ctx, "chat-account-private", target.ID, "Page.setDocumentContent", map[string]any{"frameId": tree.FrameTree.Frame.ID, "html": html}, nil); e != nil {
		t.Fatal(e)
	}
	d.targets[v.ID] = target.ID
	t.Log("Real Chromium DOM and input on a synthetic local document. Browser navigation and ChatGPT account are not qualified.")
	p, e := d.Ensure(ctx, v)
	if e != nil || !p.Ready {
		t.Fatal(p, e)
	}
	text := "Quotes: \"' <script>not executable</script>\nItaliano: perché? 中文 🔐"
	sent, e := d.Send(ctx, v, text, nil)
	if e != nil || !sent.MayHaveSent {
		t.Fatal(sent, e)
	}
	p, e = d.Observe(ctx, v)
	if e != nil || p.LastUser != text || p.LastAssistant != "Observed response" || p.UserCount != 1 {
		t.Fatalf("snapshot %+v error %v", p, e)
	}
	id, _ := d.page(ctx, v, false)
	var ok bool
	if e = d.eval(ctx, v, id, `(()=>{document.querySelector('textarea').value='human draft';return true})()`, &ok); e != nil {
		t.Fatal(e)
	}
	if _, e = d.Send(ctx, v, "must not replace", nil); e == nil {
		t.Fatal("human draft replaced")
	}
	p, _ = d.Observe(ctx, v)
	if p.Draft != "human draft" || p.UserCount != 1 {
		t.Fatal(p)
	}
	shot, e := d.Screenshot(ctx, v)
	if e != nil || len(shot["data"].(string)) < 100 {
		t.Fatal("screenshot", e)
	}
	// Native account targets are owned by the chat transport, not the work-browser namespace.
	tabs, e := tr.List(ctx, "chat-account-private")
	if e != nil || len(tabs) < 1 {
		t.Fatal(tabs, e)
	}
	var result struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
	}
	e = tr.Call(ctx, "chat-account-private", id, "Runtime.evaluate", map[string]any{"expression": "location.href", "returnByValue": true}, &result)
	if e != nil || string(result.Result.Value) != `"about:blank"` {
		t.Fatal(e, string(result.Result.Value))
	}
}

func TestNativeNewComposerAndTerminalEvidence(t *testing.T) {
	if os.Getenv("AXENRA_E2E") != "1" {
		t.Skip("real Chromium synthetic new composer fixture")
	}
	tr := browser.NewManaged(browser.ManagedOptions{Root: t.TempDir(), Headless: true, NoSandboxForTest: os.Getenv("AXENRA_TEST_NO_SANDBOX") == "1"})
	d := NewBrowser(tr)
	d.Origin = "null"
	d.TestOrigin = true
	defer d.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	b := Binding{ID: "new-chat", Account: "new", Session: "work", URL: "https://chatgpt.com/"}
	target, e := tr.Create(ctx, "chat-account-new", "about:blank")
	if e != nil {
		t.Fatal(e)
	}
	var tree struct {
		FrameTree struct {
			Frame struct {
				ID string `json:"id"`
			} `json:"frame"`
		} `json:"frameTree"`
	}
	if e = tr.Call(ctx, "chat-account-new", target.ID, "Page.getFrameTree", map[string]any{}, &tree); e != nil {
		t.Fatal(e)
	}
	html := `<!doctype html><html><body><form data-chatgpt-composer><div contenteditable="true" role="textbox" style="min-height:40px;border:1px solid"></div><button type="submit">Send</button></form><section id="turn" data-turn-key="t-new"></section><script>const form=document.querySelector('form'),editor=document.querySelector('[contenteditable]');form.onsubmit=e=>{e.preventDefault();const user=document.createElement('div');user.setAttribute('data-content-search-unit-key','t-new:user');user.setAttribute('data-message-id','u-new');user.textContent=editor.innerText;turn.append(user);const a=document.createElement('div');a.setAttribute('data-content-search-unit-key','t-new:assistant');a.setAttribute('data-message-id','a-new');a.textContent='Public final response';turn.append(a);turn.__reactFiber$fixture={memoizedProps:{entry:{id:'t-new',turn:{status:'in_progress',items:[{type:'assistant-message',phase:'analysis',content:'MUST_NOT_EXPORT_PRIVATE_SYNTHETIC_FIELD',messageId:'excluded'},{type:'user-message',message:user.textContent,messageId:'u-new',serverMessageId:'u-new'},{type:'assistant-message',phase:'final_answer',content:a.textContent,messageId:'a-new',completed:false}]}}},return:null};editor.textContent='';};</script></body></html>`
	if e = tr.Call(ctx, "chat-account-new", target.ID, "Page.setDocumentContent", map[string]any{"frameId": tree.FrameTree.Frame.ID, "html": html}, nil); e != nil {
		t.Fatal(e)
	}
	d.targets[b.ID] = target.ID
	if _, e = d.Ensure(ctx, b); e != nil {
		t.Fatal(e)
	}
	if _, e = d.Send(ctx, b, "A reviewed user message\nwith Unicode è 🔐", nil); e != nil {
		t.Fatal(e)
	}
	p, e := d.Observe(ctx, b)
	if e != nil || p.UserCount != 1 || p.LastAssistantID != "a-new" || p.TerminalEvidence != "" {
		t.Fatal(p, e)
	}
	var ok bool
	if e = d.eval(ctx, b, target.ID, `(()=>{const t=document.getElementById('turn').__reactFiber$fixture.memoizedProps.entry.turn;t.status='complete';t.items.at(-1).completed=true;return true})()`, &ok); e != nil {
		t.Fatal(e)
	}
	p, e = d.Observe(ctx, b)
	if e != nil || p.TerminalEvidence != "typed-turn" || p.LastAssistant != "Public final response" {
		t.Fatal(p, e)
	}
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), "MUST_NOT_EXPORT") {
		t.Fatal("private synthetic field projected")
	}
	if e = d.eval(ctx, b, target.ID, `(()=>{const a=document.createElement('div');a.setAttribute('data-codex-approval-surface','true');a.textContent='Approval required';document.body.append(a);return true})()`, &ok); e != nil {
		t.Fatal(e)
	}
	p, e = d.Observe(ctx, b)
	if e != nil || !p.NativeApproval {
		t.Fatal(p, e)
	}
	if _, e = d.Send(ctx, b, "must not bypass approval", nil); e == nil {
		t.Fatal("native approval bypass")
	}
}
