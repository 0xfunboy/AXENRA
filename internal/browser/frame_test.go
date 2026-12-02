package browser

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type frameTransport struct {
	mu                  sync.Mutex
	revision            uint64
	document            string
	inputs, activations int
}

func (f *frameTransport) List(context.Context, string) ([]Target, error) {
	return []Target{{ID: "a", Type: "page"}, {ID: "b", Type: "page"}}, nil
}
func (f *frameTransport) Create(context.Context, string, string) (Target, error) {
	return Target{ID: "a", Type: "page"}, nil
}
func (f *frameTransport) Activate(context.Context, string, string) error {
	f.mu.Lock()
	f.activations++
	f.mu.Unlock()
	return nil
}
func (f *frameTransport) CloseTab(context.Context, string, string) error { return nil }
func (f *frameTransport) CloseSession(string) error                      { return nil }
func (f *frameTransport) Close() error                                   { return nil }
func (f *frameTransport) Call(_ context.Context, _, _ string, m string, p map[string]any, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	v := map[string]any{}
	switch m {
	case "Page.getFrameTree":
		v = map[string]any{"frameTree": map[string]any{"frame": map[string]any{"id": "f"}}}
	case "Page.createIsolatedWorld":
		v = map[string]any{"executionContextId": 1}
	case "Runtime.evaluate":
		if p["contextId"] != 1 {
			return errors.New("probe not isolated")
		}
		v = map[string]any{"result": map[string]any{"value": frameProbe{Document: f.document, URL: "about:blank", Revision: f.revision, Width: 640, Height: 480, DPR: 2}}}
	case "Page.captureScreenshot":
		v = map[string]any{"data": "aGVsbG8="}
	case "Page.getLayoutMetrics":
		v = map[string]any{"cssLayoutViewport": map[string]any{"clientWidth": 640, "clientHeight": 480}}
	case "Input.dispatchMouseEvent", "Input.insertText", "Input.dispatchKeyEvent":
		f.inputs++
	}
	if out != nil {
		b, _ := json.Marshal(v)
		return json.Unmarshal(b, out)
	}
	return nil
}
func setupFrame(t *testing.T) (*Engine, *frameTransport) {
	f := &frameTransport{document: "1"}
	return NewEngine(f, t.TempDir()), f
}
func TestFrameObservationNeverRetargetsTools(t *testing.T) {
	e, f := setupFrame(t)
	before, _ := e.Control("s", "human")
	out, err := e.Frame(context.Background(), "s", "b")
	if err != nil {
		t.Fatal(err)
	}
	after, _ := e.Control("s", "")
	if before != after || f.activations != 0 || out["cssWidth"] != float64(640) {
		t.Fatal(out, before, after)
	}
}
func TestFrameRejectsWrongSessionStaleDOMAndOwnership(t *testing.T) {
	for _, reason := range []string{"session", "document", "dom", "epoch", "expiry", "bounds", "text-limit"} {
		t.Run(reason, func(t *testing.T) {
			e, f := setupFrame(t)
			out, err := e.Frame(context.Background(), "s", "a")
			if err != nil {
				t.Fatal(err)
			}
			sid := "s"
			id := out["frameId"].(string)
			args := map[string]any{"kind": "click", "x": 40., "y": 40.}
			switch reason {
			case "session":
				sid = "other"
			case "document":
				f.document = "2"
			case "dom":
				f.revision++
			case "epoch":
				e.Control(sid, "agent")
			case "expiry":
				ticket := e.frames[id]
				ticket.Expires = time.Now().Add(-time.Second)
				e.frames[id] = ticket
			case "bounds":
				args["x"] = 641.
			case "text-limit":
				args = map[string]any{"kind": "text", "text": string(make([]byte, 65537))}
			}
			if _, err = e.FrameInput(context.Background(), sid, id, args); err == nil {
				t.Fatal("unsafe frame accepted")
			}
			if f.inputs != 0 {
				t.Fatal("input leaked", f.inputs)
			}
		})
	}
}
func TestFrameConsumptionIsExactlyOnceUnderConcurrency(t *testing.T) {
	e, f := setupFrame(t)
	out, err := e.Frame(context.Background(), "s", "a")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var good atomic.Int32
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, er := e.FrameInput(context.Background(), "s", out["frameId"].(string), map[string]any{"kind": "text", "text": "once"})
			if er == nil {
				good.Add(1)
			}
		}()
	}
	wg.Wait()
	if good.Load() != 1 || f.inputs != 1 {
		t.Fatal(good.Load(), f.inputs)
	}
}
func TestRetiredTaskKeepsArtifacts(t *testing.T) {
	e, _ := setupFrame(t)
	a, err := SaveArtifact(e.Data, "task-s", "receipt.txt", []byte("proof"))
	if err != nil {
		t.Fatal(err)
	}
	if err = e.RetireTask("task-s"); err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyArtifact(e.Data, "task-s", a.ID); err != nil {
		t.Fatal(err)
	}
	if err = e.RetireTask("s"); err == nil {
		t.Fatal("non task retired")
	}
}
