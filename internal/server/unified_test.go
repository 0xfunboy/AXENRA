package server

import (
	"axenra.local/app/internal/browser"
	"axenra.local/app/internal/chat"
	"axenra.local/app/internal/control"
	"axenra.local/app/internal/taskboard"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func bindTest(t *testing.T, s *Server) chat.Binding {
	t.Helper()
	b, e := s.Chat.Put(chat.Binding{ID: "chat-test", Session: "one", Account: "default", Name: "Workspace review"}, 0)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func TestTriggerScopesAndRevocation(t *testing.T) {
	s, h, _ := setup(t)
	b := bindTest(t, s)
	g, token, e := s.Grants.Mint(control.Grant{Label: "trigger", Chats: []string{b.ID}, Actions: []string{"read"}, Expires: time.Now().Add(time.Hour)})
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		method, path string
		body         any
		allow        bool
	}{{"GET", "/v1/inputs?chatId=" + b.ID, nil, true}, {"POST", "/v1/inputs", chat.Input{ID: "denied", ChatID: b.ID, Revision: b.Revision, Text: "test"}, false}, {"GET", "/v1/config", nil, false}, {"GET", "/v1/events", nil, false}, {"POST", "/v1/ui-ticket", nil, false}, {"GET", "/v1/inputs?chatId=other", nil, false}} {
		code, body, _ := request(t, s, h, tc.method, tc.path, token, tc.body, nil)
		if (code >= 200 && code < 300) != tc.allow {
			t.Fatal(tc.path, code, body)
		}
	}
	s.Grants.Revoke(g.ID)
	code, _, _ := request(t, s, h, "GET", "/v1/chats", token, nil, nil)
	if code != 401 {
		t.Fatal(code)
	}
}
func TestIdentityRejectedBeforeMutation(t *testing.T) {
	s, h, _ := setup(t)
	code, _, _ := request(t, s, h, "POST", "/v1/sessions", s.Token, map[string]any{"id": "wrong", "workspace": t.TempDir()}, map[string]string{"X-AXENRA-Expected-Instance": "other"})
	if code < 400 {
		t.Fatal(code)
	}
	if _, ok := s.Config.Session("wrong"); ok {
		t.Fatal("mutated wrong controller")
	}
}
func TestBoundSessionCannotRetargetOrDelete(t *testing.T) {
	s, h, _ := setup(t)
	bindTest(t, s)
	for _, tc := range []struct {
		m, p string
		body any
	}{{"POST", "/v1/sessions", Session{ID: "one", Workspace: t.TempDir()}}, {"DELETE", "/v1/sessions?session=one", nil}} {
		code, v, _ := request(t, s, h, tc.m, tc.p, s.Token, tc.body, nil)
		if code != 400 {
			t.Fatal(code, v)
		}
	}
}
func TestUITicketSingleUseAndCookie(t *testing.T) {
	s, h, _ := setup(t)
	_, v, _ := request(t, s, h, "POST", "/v1/ui-ticket", s.Token, nil, nil)
	ticket, _ := v["ticket"].(string)
	if ticket == "" {
		t.Fatal(v)
	}
	code, v, hdr := request(t, s, h, "POST", "/v1/ui/login", "", map[string]string{"ticket": ticket}, nil)
	if code != 200 {
		t.Fatal(code, v)
	}
	cookie := hdr.Get("Set-Cookie")
	if !strings.Contains(cookie, "HttpOnly") || !strings.Contains(cookie, "SameSite=Strict") {
		t.Fatal(cookie)
	}
	code, _, _ = request(t, s, h, "GET", "/v1/health", "", nil, map[string]string{"Cookie": strings.Split(cookie, ";")[0]})
	if code != 200 {
		t.Fatal(code)
	}
	code, _, _ = request(t, s, h, "POST", "/v1/ui/login", "", map[string]string{"ticket": ticket}, nil)
	if code != 401 {
		t.Fatal("ticket replay", code)
	}
}
func TestPublicMCPIsolation(t *testing.T) {
	s, h, _ := setup(t)
	b := bindTest(t, s)
	code, v, _ := request(t, s, h, "POST", "/v1/connectors", s.Token, map[string]string{"chatId": b.ID, "baseUrl": "https://tools.example.test", "label": "test"}, nil)
	if code != 200 {
		t.Fatal(code, v)
	}
	endpoint := v["url"].(string)
	p := strings.TrimPrefix(endpoint, "https://tools.example.test")
	pub := httptest.NewServer(http.HandlerFunc(s.PublicMCP))
	defer pub.Close()
	for _, path := range []string{"/", "/v1/health", "/v1/files", "/mcp/wrong"} {
		resp, e := http.Get(pub.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		resp.Body.Close()
		if resp.StatusCode < 400 {
			t.Fatal(path, resp.StatusCode)
		}
	}
	init := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","clientInfo":{"name":"test","version":"1"},"capabilities":{}}}`
	resp, e := http.Post(pub.URL+p, "application/json", strings.NewReader(init))
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), s.Token) {
		t.Fatal("admin token exposed")
	}
	request(t, s, h, "DELETE", "/v1/connectors?id="+v["id"].(string), s.Token, nil, nil)
	resp, _ = http.Post(pub.URL+p, "application/json", strings.NewReader(init))
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatal(resp.StatusCode)
	}
}
func TestAttachmentRegistrationPreservesFilenameAndScope(t *testing.T) {
	s, h, _ := setup(t)
	b := bindTest(t, s)
	code, out, _ := request(t, s, h, "POST", "/v1/attachments", s.Token, map[string]any{"chatId": b.ID, "name": "readme.md", "data": []byte("# test")}, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	paths, e := s.resolveAttachments(b, []string{out["id"].(string)})
	if e != nil || len(paths) != 1 || filepath.Base(paths[0]) != "readme.md" {
		t.Fatal(paths, e)
	}
	b.ID = "other"
	if _, e = s.resolveAttachments(b, []string{out["id"].(string)}); e == nil {
		t.Fatal("cross chat attachment")
	}
}
func TestGoWASMControlRoomChromium(t *testing.T) {
	if os.Getenv("AXENRA_E2E") != "1" {
		t.Skip("set AXENRA_E2E=1 for real Chromium WASM UI")
	}
	s, h, root := setup(t)
	b := bindTest(t, s)
	workBrowser := browser.NewManaged(browser.ManagedOptions{Root: t.TempDir(), Headless: true, NoSandboxForTest: os.Getenv("AXENRA_TEST_NO_SANDBOX") == "1"})
	defer workBrowser.Close()
	s.Engine.Transport = workBrowser
	_, _, err := s.Tasks.Create(taskboard.Definition{ID: "acceptance", Session: "one", Title: "Verify a release checklist", URL: "about:blank", Checks: []taskboard.Check{{Kind: "title", Expected: "Release verification"}}})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "README.md"), []byte("# AXENRA\nReal Go WebAssembly UI acceptance fixture.\n"), 0644)
	_, _, _ = request(t, s, h, "POST", "/v1/ui-ticket", s.Token, nil, nil)
	tr := browser.NewManaged(browser.ManagedOptions{Root: t.TempDir(), Headless: true, NoSandboxForTest: os.Getenv("AXENRA_TEST_NO_SANDBOX") == "1"})
	defer tr.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	tab, e := tr.Create(ctx, "ui", "about:blank")
	if e != nil {
		t.Fatal(e)
	}
	eval := func(expr string) json.RawMessage {
		t.Helper()
		var out struct {
			Result struct {
				Value json.RawMessage `json:"value"`
			} `json:"result"`
			Exception json.RawMessage `json:"exceptionDetails"`
		}
		if e := tr.Call(ctx, "ui", tab.ID, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true}, &out); e != nil {
			t.Fatal(e)
		}
		if len(out.Exception) > 0 {
			t.Fatal(string(out.Exception))
		}
		return out.Result.Value
	}

	// This environment prohibits ALL URL navigation, including localhost. Keep its policy intact.
	// The real WASM UI runs in a synthetic document; only fetch transport is relayed by this test.
	html, e := webFiles.ReadFile("web/index.html")
	if e != nil {
		t.Fatal(e)
	}
	css, _ := webFiles.ReadFile("web/style.css")
	html = []byte(strings.ReplaceAll(string(html), `<link href="/style.css" rel="stylesheet"/>`, "<style>"+string(css)+"</style>"))
	mark, _ := webFiles.ReadFile("web/mark.svg")
	html = []byte(strings.ReplaceAll(string(html), `src="/mark.svg"`, `src="data:image/svg+xml;base64,`+base64.StdEncoding.EncodeToString(mark)+`"`))
	html = []byte(strings.ReplaceAll(string(html), `<script src="/wasm_exec.js"></script><script src="/boot.js"></script>`, ""))
	var tree struct {
		FrameTree struct {
			Frame struct {
				ID string `json:"id"`
			} `json:"frame"`
		} `json:"frameTree"`
	}
	if e = tr.Call(ctx, "ui", tab.ID, "Page.getFrameTree", map[string]any{}, &tree); e != nil {
		t.Fatal(e)
	}
	if e = tr.Call(ctx, "ui", tab.ID, "Page.setDocumentContent", map[string]any{"frameId": tree.FrameTree.Frame.ID, "html": string(html)}, nil); e != nil {
		t.Fatal(e)
	}
	// An opaque about:blank origin has no Web Storage. This explicit test-only
	// in-memory adapter exercises the UI request guard; durable storage is tested
	// independently. Production code is not replaced or modified.
	eval(`(()=>{const m=new Map();Object.defineProperty(window,'localStorage',{value:{getItem:k=>m.has(k)?m.get(k):null,setItem:(k,v)=>m.set(k,String(v)),removeItem:k=>m.delete(k)}});return true})()`)
	eval(`(()=>{window.__fetchQueue=[];window.__fetchPending=new Map();let seq=0;window.fetch=(url,opt={})=>new Promise((resolve,reject)=>{const id=++seq;__fetchPending.set(id,{resolve,reject});const body=opt.body?new TextDecoder().decode(opt.body):'';__fetchQueue.push({id,url:String(url),method:opt.method||'GET',body})});window.__fetchResolve=(id,status,body)=>{const p=__fetchPending.get(id);__fetchPending.delete(id);p.resolve(new Response(body,{status,headers:{'content-type':'application/json'}}))};return true})()`)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	relayDone := make(chan struct{})
	defer func() { cancel(); <-relayDone }()
	go func() {
		defer close(relayDone)
		for ctx.Err() == nil {
			var out struct {
				Result struct {
					Value json.RawMessage `json:"value"`
				} `json:"result"`
			}
			if e := tr.Call(ctx, "ui", tab.ID, "Runtime.evaluate", map[string]any{"expression": "JSON.stringify(__fetchQueue.splice(0))", "returnByValue": true}, &out); e != nil {
				return
			}
			var text string
			json.Unmarshal(out.Result.Value, &text)
			var requests []struct {
				ID     int    `json:"id"`
				URL    string `json:"url"`
				Method string `json:"method"`
				Body   string `json:"body"`
			}
			json.Unmarshal([]byte(text), &requests)
			for _, q := range requests {
				path := strings.TrimPrefix(q.URL, "null")
				if !strings.HasPrefix(path, "/v1/") {
					continue
				}
				req, _ := http.NewRequestWithContext(ctx, q.Method, h.URL+path, strings.NewReader(q.Body))
				req.Header.Set("Content-Type", "application/json")
				resp, e := client.Do(req)
				if e != nil {
					continue
				}
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				encoded, _ := json.Marshal(string(body))
				expr := fmt.Sprintf("__fetchResolve(%d,%d,%s)", q.ID, resp.StatusCode, encoded)
				tr.Call(ctx, "ui", tab.ID, "Runtime.evaluate", map[string]any{"expression": expr}, nil)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()
	runtimeJS, _ := webFiles.ReadFile("web/wasm_exec.js")
	eval(string(runtimeJS) + ";true")
	wasm, _ := webFiles.ReadFile("web/ui.wasm")
	encoded, _ := json.Marshal(base64.StdEncoding.EncodeToString(wasm))
	eval(`(()=>{const go=new Go();const bytes=Uint8Array.from(atob(` + string(encoded) + `),c=>c.charCodeAt(0));WebAssembly.instantiate(bytes,go.importObject).then(r=>go.run(r.instance));return true})()`)
	// Begin with a real local-controller authentication request, through the relay.
	time.Sleep(500 * time.Millisecond)
	token, _ := json.Marshal(s.Token)
	eval(`(()=>{document.querySelector('#token').value=` + string(token) + `;document.querySelector('#login-button').click();return true})()`)
	t.Log("Real Go WASM/DOM/Chromium; fetch relayed by test to real HTTP server because URLBlocklist=* is enforced. No external navigation or real login tested.")
	wait := func(expr string) {
		t.Helper()
		for n := 0; n < 150; n++ {
			if string(eval(expr)) == "true" {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("UI timed out: %s body=%s", expr, eval("document.body.innerText"))
	}
	wait(`!document.querySelector('#app').classList.contains('hidden') && document.querySelectorAll('#chats button').length===1`)
	eval(`document.querySelector('#chats button').click();true`)
	wait(`document.querySelector('#workspace').value==='one'`)
	eval(`document.querySelector('#tab-files').click();document.querySelector('#browse').click();true`)
	wait(`document.querySelectorAll('#file-list button').length>0`)
	eval(`Array.from(document.querySelectorAll('#file-list button')).find(e=>e.textContent.includes('README.md')).click();true`)
	wait(`document.querySelector('#editor').value.includes('acceptance fixture')`)
	// A different explorer selection must never silently change the open editor's save target.
	eval(`(()=>{const s=document.querySelector('#workspace');s.value='two';s.dispatchEvent(new Event('change'));document.querySelector('#editor').value='# Changed safely in original workspace';document.querySelector('#editor').dispatchEvent(new Event('input'));document.querySelector('#save').click();return true})()`)
	wait(`document.querySelector('#notification').textContent.includes('Saved and verified')`)
	raw, _ := os.ReadFile(filepath.Join(root, "README.md"))
	if !bytes.Contains(raw, []byte("Changed safely")) {
		t.Fatal("original root not saved", string(raw))
	}
	other, _ := s.Config.Session("two")
	if _, e = os.Stat(filepath.Join(other.Workspace, "README.md")); !os.IsNotExist(e) {
		t.Fatal("saved in wrong root", e)
	}
	capture := func(name string, width, height int) {
		t.Helper()
		out := ""
		if dir := os.Getenv("AXENRA_EVIDENCE_DIR"); dir != "" {
			out = filepath.Join(dir, name+".png")
		}
		if name == "browser" && os.Getenv("AXENRA_UI_SCREENSHOT") != "" {
			out = os.Getenv("AXENRA_UI_SCREENSHOT")
		}
		if out == "" {
			return
		}
		if e := tr.Call(ctx, "ui", tab.ID, "Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": height, "deviceScaleFactor": 1, "mobile": false}, nil); e != nil {
			t.Fatal(e)
		}
		time.Sleep(100 * time.Millisecond)
		var shot struct {
			Data string `json:"data"`
		}
		if e := tr.Call(ctx, "ui", tab.ID, "Page.captureScreenshot", map[string]any{"format": "png"}, &shot); e != nil {
			t.Fatal(e)
		}
		png, e := base64.StdEncoding.DecodeString(shot.Data)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.MkdirAll(filepath.Dir(out), 0755); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(out, png, 0644); e != nil {
			t.Fatal(e)
		}
	}
	capture("files", 1600, 1000)
	eval(`(()=>{const s=document.querySelector('#workspace');s.value='one';s.dispatchEvent(new Event('change'));document.querySelector('#tab-tasks').click();return true})()`)
	wait(`document.querySelectorAll('.task-card').length===1`)
	// Exercise the actual task form, not a direct test-only endpoint.
	eval(`document.querySelector('#new-task').click();true`)
	wait(`document.querySelector('#task-dialog').open`)
	eval(`(()=>{document.querySelector('#task-title-input').value='Review the release notes';document.querySelector('#task-url-input').value='https://example.com';document.querySelector('#task-check-value').value='Example Domain';document.querySelector('#task-create').click();return true})()`)
	wait(`!document.querySelector('#task-dialog').open && document.querySelectorAll('.task-card').length===2`)
	for _, queued := range s.Tasks.List("one") {
		if queued.State != "queued" || queued.Tab != "" {
			t.Fatal("creating tasks started a browser", queued)
		}
	}
	eval(`(()=>{const card=Array.from(document.querySelectorAll('.task-card')).find(x=>x.textContent.includes('Verify a release checklist'));Array.from(card.querySelectorAll('button')).find(x=>x.textContent==='Open isolated task').click();return true})()`)
	wait(`document.querySelector('#browser-task-label').textContent==='Verify a release checklist' && !document.querySelector('#work-image').classList.contains('hidden')`)
	task, e := s.Tasks.Get("acceptance")
	if e != nil || task.Tab == "" {
		t.Fatal(task, e)
	}
	// Populate only an owned about:blank test tab. No navigation policy is bypassed.
	var workTree struct {
		FrameTree struct {
			Frame struct {
				ID string `json:"id"`
			} `json:"frame"`
		} `json:"frameTree"`
	}
	if e = workBrowser.Call(ctx, task.BrowserSession, task.Tab, "Page.getFrameTree", map[string]any{}, &workTree); e != nil {
		t.Fatal(e)
	}
	fixture := `<!doctype html><html><head><title>Release verification</title><style>body{background:#f5f4ee;color:#1b2831;font:16px/1.7 system-ui;margin:0;padding:48px}small{font:11px monospace;letter-spacing:2px;color:#776453}h1{font-size:38px;line-height:1.15;margin:24px 0 14px}p{max-width:590px;color:#596570}.card{margin-top:28px;border-top:1px solid #d5d6cf;padding-top:18px}.row{display:flex;justify-content:space-between;border-bottom:1px solid #e0e1d9;padding:14px 0;max-width:600px}b{color:#2f765b}button{background:#213849;color:white;border:0;padding:12px 18px;margin-top:28px}footer{margin-top:42px;font:12px monospace;color:#667683}</style></head><body><small>LOCAL ACCEPTANCE FIXTURE / NOT A LIVE WEBSITE</small><h1>Release verification</h1><p>This page belongs to an isolated browser task. Its title is checked by the running controller, and screenshots are stored as verifiable artifacts.</p><div class="card"><div class="row"><span>Task browser</span><b>Separate profile</b></div><div class="row"><span>Expected page title</span><b>Release verification</b></div><div class="row"><span>Screenshot artifact</span><span>Save from the workbench</span></div></div><button>Review local fixture</button><footer>Synthetic test content. No ChatGPT account or user server is connected.</footer></body></html>`
	if e = workBrowser.Call(ctx, task.BrowserSession, task.Tab, "Page.setDocumentContent", map[string]any{"frameId": workTree.FrameTree.Frame.ID, "html": fixture}, nil); e != nil {
		t.Fatal(e)
	}
	eval(`document.querySelector('#work-capture').click();true`)
	wait(`document.querySelector('#work-image').naturalWidth>0 && document.querySelector('#frame-status').textContent.includes('human')`)
	time.Sleep(200 * time.Millisecond)
	capture("browser", 1600, 1000)
	eval(`document.querySelector('#work-save-shot').click();true`)
	wait(`document.querySelector('#notification').textContent.includes('Screenshot artifact recorded')`)
	eval(`document.querySelector('#tab-evidence').click();true`)
	wait(`document.querySelectorAll('.evidence-card').length>=1`)
	capture("evidence", 1600, 1000)
	eval(`document.querySelector('#tab-tasks').click();true`)
	wait(`Array.from(document.querySelectorAll('.task-card')).some(x=>x.textContent.includes('revision 5') && x.textContent.includes('Verify checks'))`)
	eval(`Array.from(document.querySelectorAll('.task-card button')).find(x=>x.textContent==='Verify checks').click();true`)
	wait(`document.querySelector('.task-card[data-state="verified"]')!==null`)
	task, e = s.Tasks.Get("acceptance")
	if e != nil || task.State != "verified" || len(task.Evidence) != 1 || !task.Evidence[0].Passed {
		t.Fatal(task, e)
	}
	capture("tasks", 1600, 1000)
	eval(`document.querySelector('#tab-machines').click();true`)
	wait(`document.querySelectorAll('.machine-card').length>=1`)
	capture("machines", 1600, 1000)
	// A responsive UI must not grow the document beyond its viewport.
	tr.Call(ctx, "ui", tab.ID, "Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 1, "mobile": false}, nil)
	time.Sleep(100 * time.Millisecond)
	if string(eval(`document.documentElement.scrollWidth<=window.innerWidth+1`)) != "true" {
		t.Fatal("responsive overflow", string(eval(`JSON.stringify(Array.from(document.querySelectorAll('*')).filter(x=>x.getBoundingClientRect().right>innerWidth+1).map(x=>({tag:x.tagName,id:x.id,class:x.className,width:x.getBoundingClientRect().width,right:x.getBoundingClientRect().right})).slice(0,25))`)))
	}
	capture("mobile", 390, 844)
	t.Log("Actual Go/WASM UI form, task creation without startup, separate Chromium task, frame capture, saved artifact, explicit title verification and passive inventory passed. Synthetic fixture; in-memory test Web Storage; no real ChatGPT/SSH/OS desktop login.")

	if b.Session != "one" {
		t.Fatal("fixture target")
	}
}

func TestPublicMultiWorkspaceScopeAndRetargetRevocation(t *testing.T) {
	s, h, _ := setup(t)
	b, e := s.Chat.Put(chat.Binding{ID: "multi", Session: "one", AdditionalSessions: []string{"two"}, Account: "default"}, 0)
	if e != nil {
		t.Fatal(e)
	}
	cfg, _ := s.Config.Session("two")
	os.WriteFile(filepath.Join(cfg.Workspace, "target.txt"), []byte("correct remote-style target"), 0644)
	s.Engine.Control("two", "agent")
	code, v, _ := request(t, s, h, "POST", "/v1/connectors", s.Token, map[string]string{"chatId": b.ID, "baseUrl": "https://tools.example.test"}, nil)
	if code != 200 {
		t.Fatal(code, v)
	}
	path := strings.TrimPrefix(v["url"].(string), "https://tools.example.test")
	pub := httptest.NewServer(http.HandlerFunc(s.PublicMCP))
	defer pub.Close()
	code, v, hdr := request(t, s, pub, "POST", path, "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "fixture", "version": "1"}}}, nil)
	if code != 200 {
		t.Fatal(code, v)
	}
	headers := map[string]string{"Mcp-Session-Id": hdr.Get("Mcp-Session-Id")}
	code, v, _ = request(t, s, pub, "POST", path, "", map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"}, headers)
	raw, _ := json.Marshal(v)
	if code != 200 || !bytes.Contains(raw, []byte(`workspace-targets`)) {
		t.Fatal(code, string(raw))
	}
	_, v, _ = request(t, s, pub, "POST", path, "", map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{"name": "workspace-call", "arguments": map[string]any{"session": "two", "tool": "workspace-read", "arguments": map[string]any{"path": "target.txt"}}}}, headers)
	raw, _ = json.Marshal(v)
	if !bytes.Contains(raw, []byte("correct remote-style target")) {
		t.Fatal(string(raw))
	}
	_, v, _ = request(t, s, pub, "POST", path, "", map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": map[string]any{"name": "workspace-call", "arguments": map[string]any{"session": "unlisted", "tool": "workspace-read", "arguments": map[string]any{"path": "target.txt"}}}}, headers)
	raw, _ = json.Marshal(v)
	if !bytes.Contains(raw, []byte("not authorized")) {
		t.Fatal(string(raw))
	}
	b.AdditionalSessions = nil
	if _, e = s.Chat.Put(b, b.Revision); e != nil {
		t.Fatal(e)
	}
	code, _, _ = request(t, s, pub, "POST", path, "", map[string]any{"jsonrpc": "2.0", "id": 5, "method": "tools/list"}, headers)
	if code != 403 {
		t.Fatal("old scope remains active", code)
	}
}
func TestExternalApprovalCannotSurviveTakeover(t *testing.T) {
	s, _, work := setup(t)
	s.Engine.Control("one", "agent")
	done := make(chan error, 1)
	go func() {
		_, e := (backend{s: s, session: "one"}).CallTool(context.Background(), "workspace-write", map[string]any{"path": "never.txt", "content": "wrong", "expectedRevision": "missing"})
		done <- e
	}()
	var id string
	for i := 0; i < 100; i++ {
		a := s.Approvals.Approvals()
		if len(a) > 0 {
			id = a[0].ID
			break
		}
		time.Sleep(time.Millisecond)
	}
	if id == "" {
		t.Fatal("approval missing")
	}
	s.Engine.Control("one", "human")
	s.Engine.Control("one", "agent")
	s.Approvals.Approve(id, true)
	if e := <-done; e == nil {
		t.Fatal("stale action executed")
	}
	if _, e := os.Stat(filepath.Join(work, "never.txt")); !os.IsNotExist(e) {
		t.Fatal("file was written")
	}
}
