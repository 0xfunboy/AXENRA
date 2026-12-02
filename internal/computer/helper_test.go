package computer

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestNativeBoundaryReportsUnavailableRatherThanFakeSuccess(t *testing.T) {
	h := New(t.TempDir())
	raw, e := h.Call(context.Background(), "hello", nil)
	if e != nil {
		t.Fatal(e)
	}
	var v map[string]any
	json.Unmarshal(raw, &v)
	if v["available"] != false || v["globalInput"] != false {
		t.Fatal(v)
	}
	if _, e = h.Call(context.Background(), "click", map[string]any{"x": 1}); e == nil {
		t.Fatal("unsupported action pretended success")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = h.Call(ctx, "hello", nil); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
