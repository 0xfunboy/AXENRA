package browser

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestChromiumFrameCapabilitiesAndIsolatedProbe(t *testing.T) {
	if os.Getenv("AXENRA_E2E") != "1" {
		t.Skip("set AXENRA_E2E=1 for actual Chromium frame capability tests")
	}
	m := NewManaged(ManagedOptions{Root: t.TempDir(), Headless: true, NoSandboxForTest: os.Getenv("AXENRA_TEST_NO_SANDBOX") == "1"})
	defer m.Close()
	e := NewEngine(m, t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	const sid = "frame-fixture"
	tab, er := m.Create(ctx, sid, "about:blank")
	if er != nil {
		t.Fatal(er)
	}
	if _, er = e.evaluate(ctx, sid, tab.ID, `document.body.innerHTML='<button style="width:140px;height:100px" onclick="window.clicks=(window.clicks||0)+1">Test target</button>';window.__axenraFrameClock={rev:999};true`, true); er != nil {
		t.Fatal(er)
	}
	if _, er = e.ConfigureViewport(ctx, sid, ViewportSettings{Tab: tab.ID, Width: 640, Height: 480, DPR: 2}); er != nil {
		t.Fatal(er)
	}
	// Chromium applies device metrics before its compositor has necessarily
	// produced a raster. Waiting for a capturable frame is a fixture readiness
	// barrier; it never repeats input or weakens capability checks.
	capture := func(t *testing.T) map[string]any {
		t.Helper()
		var v map[string]any
		var er error
		for n := 0; n < 20; n++ {
			v, er = e.Frame(ctx, sid, tab.ID)
			if er == nil {
				return v
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal(er)
		return nil
	}
	t.Run("CSSCoordinatesWithDPR2", func(t *testing.T) {
		v := capture(t)
		if number(v, "cssWidth", 0) != 640 {
			t.Fatal(v["cssWidth"])
		}
		if _, er := e.FrameInput(ctx, sid, str(v, "frameId"), map[string]any{"kind": "click", "x": 40, "y": 40}); er != nil {
			t.Fatal(er)
		}
		n, er := e.evaluate(ctx, sid, tab.ID, "window.clicks", true)
		if er != nil || n != float64(1) {
			t.Fatal(n, er)
		}
		if _, er = e.FrameInput(ctx, sid, str(v, "frameId"), map[string]any{"kind": "text", "text": "replay"}); er == nil {
			t.Fatal("replay")
		}
	})
	t.Run("DOMMutationRefused", func(t *testing.T) {
		v := capture(t)
		e.evaluate(ctx, sid, tab.ID, `document.body.setAttribute('data-change','yes');true`, true)
		if _, er := e.FrameInput(ctx, sid, str(v, "frameId"), map[string]any{"kind": "click", "x": 40, "y": 40}); er == nil {
			t.Fatal("stale layout")
		}
	})
	t.Run("PageCannotForgeProbeCounter", func(t *testing.T) {
		v := capture(t)
		e.evaluate(ctx, sid, tab.ID, `window.__axenraFrameClock.rev=0;document.body.appendChild(document.createElement('p'));true`, true)
		if _, er := e.FrameInput(ctx, sid, str(v, "frameId"), map[string]any{"kind": "click", "x": 40, "y": 40}); er == nil {
			t.Fatal("page forged isolated observer")
		}
	})
	t.Run("TakeoverRevokesFrame", func(t *testing.T) {
		v := capture(t)
		e.Control(sid, "agent")
		if _, er := e.FrameInput(ctx, sid, str(v, "frameId"), map[string]any{"kind": "click", "x": 40, "y": 40}); er == nil {
			t.Fatal("revoked epoch")
		}
		e.Control(sid, "human")
	})
	t.Run("ViewportChangeRefused", func(t *testing.T) {
		v := capture(t)
		e.ConfigureViewport(ctx, sid, ViewportSettings{Tab: tab.ID, Width: 800, Height: 600, DPR: 1})
		if _, er := e.FrameInput(ctx, sid, str(v, "frameId"), map[string]any{"kind": "click", "x": 40, "y": 40}); er == nil {
			t.Fatal("old geometry")
		}
	})
}
