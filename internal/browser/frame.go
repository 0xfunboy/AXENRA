package browser

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	"axenra.local/app/internal/store"
)

// A frame capability ties a human input to the exact tab, control epoch and
// observed document/viewport. It is one-use and short-lived. It is not a claim
// that a screenshot semantically describes a whole task or remote desktop.
type frameTicket struct {
	ID, Session, Tab string
	Epoch            uint64
	Probe            frameProbe
	Expires          time.Time
}
type frameProbe struct {
	Document string  `json:"document"`
	URL      string  `json:"url"`
	Revision uint64  `json:"revision"`
	Width    float64 `json:"width"`
	Height   float64 `json:"height"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	DPR      float64 `json:"dpr"`
}

const probeJS = `(()=>{let s=globalThis.__axenraFrameClock;if(!s){s={rev:0};Object.defineProperty(globalThis,'__axenraFrameClock',{value:s});new MutationObserver(()=>{s.rev++}).observe(document,{subtree:true,childList:true,attributes:true,characterData:true})}return {document:String(performance.timeOrigin),url:location.href,revision:s.rev,width:innerWidth,height:innerHeight,x:scrollX,y:scrollY,dpr:devicePixelRatio}})()`

func (e *Engine) probe(ctx context.Context, sid, tid string) (frameProbe, error) {
	// Probe in an isolated JavaScript world so a page cannot replace the private
	// observer or spoof its counter through its own global variables.
	var tree struct {
		FrameTree struct {
			Frame struct {
				ID string `json:"id"`
			} `json:"frame"`
		} `json:"frameTree"`
	}
	if err := e.Transport.Call(ctx, sid, tid, "Page.getFrameTree", map[string]any{}, &tree); err != nil {
		return frameProbe{}, err
	}
	var world struct {
		ID int `json:"executionContextId"`
	}
	if err := e.Transport.Call(ctx, sid, tid, "Page.createIsolatedWorld", map[string]any{"frameId": tree.FrameTree.Frame.ID, "worldName": "axenra-frame-observer"}, &world); err != nil {
		return frameProbe{}, err
	}
	if world.ID <= 0 {
		return frameProbe{}, errors.New("isolated observation world unavailable")
	}
	var result struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
		Exception json.RawMessage `json:"exceptionDetails"`
	}
	if err := e.Transport.Call(ctx, sid, tid, "Runtime.evaluate", map[string]any{"expression": probeJS, "contextId": world.ID, "returnByValue": true}, &result); err != nil {
		return frameProbe{}, err
	}
	if len(result.Exception) > 0 {
		return frameProbe{}, errors.New("isolated document probe failed")
	}
	v := result.Result.Value
	b, err := json.Marshal(v)
	if err != nil {
		return frameProbe{}, err
	}
	var p frameProbe
	err = json.Unmarshal(b, &p)
	if err == nil && (p.Document == "" || p.Width <= 0 || p.Height <= 0 || p.Width*p.Height > 64e6) {
		err = errors.New("document geometry unavailable")
	}
	return p, err
}
func lockOperation(ctx context.Context, s *session) error {
	for {
		if s.op.TryLock() {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}
func (e *Engine) Frame(ctx context.Context, sid, tab string) (map[string]any, error) {
	s, err := e.get(sid)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err = lockOperation(ctx, s); err != nil {
		return nil, err
	}
	defer s.op.Unlock()
	c, err := e.Control(sid, "")
	if err != nil {
		return nil, err
	}
	ctx = context.WithValue(ctx, observationContextKey{}, observationTarget{Tab: c.Tab})
	tid, err := e.target(ctx, sid, s, map[string]any{"tab": tab})
	if err != nil {
		return nil, err
	}
	before, err := e.probe(ctx, sid, tid)
	if err != nil {
		return nil, err
	}
	v, err := e.screenshot(ctx, sid, tid, map[string]any{})
	if err != nil {
		return nil, err
	}
	after, err := e.probe(ctx, sid, tid)
	if err != nil {
		return nil, err
	}
	current, _ := e.Control(sid, "")
	if before != after || current.Epoch != c.Epoch {
		return nil, errors.New("frame changed during capture; observe again")
	}
	out, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("invalid screenshot result")
	}
	now := time.Now().UTC()
	id := store.ID()
	ticket := frameTicket{id, sid, tid, c.Epoch, after, now.Add(8 * time.Second)}
	e.frameMu.Lock()
	if e.frames == nil {
		e.frames = map[string]frameTicket{}
	}
	for k, v := range e.frames {
		if now.After(v.Expires) {
			delete(e.frames, k)
		}
	}
	if len(e.frames) >= 256 {
		e.frameMu.Unlock()
		return nil, errors.New("frame capability budget exceeded")
	}
	e.frames[id] = ticket
	e.frameMu.Unlock()
	out["frameId"] = id
	out["session"] = sid
	out["tab"] = tid
	out["epoch"] = c.Epoch
	out["owner"] = c.Owner
	out["capturedAt"] = now
	out["expires"] = ticket.Expires
	out["cssWidth"] = after.Width
	out["cssHeight"] = after.Height
	out["url"] = after.URL
	return out, nil
}
func (e *Engine) FrameInput(ctx context.Context, sid, id string, args map[string]any) (any, error) {
	e.frameMu.Lock()
	t, ok := e.frames[id]
	delete(e.frames, id)
	e.frameMu.Unlock()
	if !ok || t.Session != sid || time.Now().After(t.Expires) {
		return nil, errors.New("frame expired, already used or belongs to a different session")
	}
	s, err := e.get(sid)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err = lockOperation(ctx, s); err != nil {
		return nil, err
	}
	defer s.op.Unlock()
	c, err := e.Control(sid, "")
	if err != nil {
		return nil, err
	}
	if c.Owner != "human" || c.Epoch != t.Epoch {
		return nil, errors.New("control changed since the captured frame; take control and capture again")
	}
	ctx = context.WithValue(ctx, observationContextKey{}, observationTarget{Tab: t.Tab})
	if _, err = e.target(ctx, sid, s, map[string]any{"tab": t.Tab}); err != nil {
		return nil, err
	}
	p, err := e.probe(ctx, sid, t.Tab)
	if err != nil {
		return nil, err
	}
	if time.Now().After(t.Expires) {
		return nil, errors.New("frame expired while waiting; recapture before input")
	}
	if p != t.Probe {
		return nil, errors.New("page, layout or viewport changed; stale frame input refused")
	}
	if len(str(args, "text")) > 65536 || len(str(args, "key")) > 80 {
		return nil, errors.New("manual input byte budget exceeded")
	}
	a := clone(args)
	a["tab"] = t.Tab
	if kind := str(a, "kind"); kind == "click" || kind == "wheel" {
		x, y := number(a, "x", -1), number(a, "y", -1)
		if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) || x < 0 || y < 0 || x >= p.Width || y >= p.Height {
			return nil, errors.New("input outside observed CSS viewport")
		}
	}
	// No Run() call here: we already hold the same operation lock. Check ownership
	// again immediately before dispatch, and cancel input on a concurrent takeover.
	s.mu.Lock()
	if s.control.Epoch != t.Epoch || s.control.Owner != "human" {
		s.mu.Unlock()
		return nil, errors.New("control lease revoked")
	}
	s.cancel = cancel
	s.control.Active = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.cancel = nil; s.control.Active = false; s.mu.Unlock() }()
	result, err := e.input(ctx, sid, t.Tab, a)
	if e.Events != nil {
		e.Events(sid, "browser.frame-input", map[string]any{"frameId": id, "kind": str(a, "kind"), "ok": err == nil})
	}
	return result, err
}
