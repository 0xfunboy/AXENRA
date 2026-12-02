// Package computer reserves the OS-wide native-access capability boundary.
// Browser controls are implemented in Go/CDP. This edition deliberately does not
// ship the former Python/PowerShell accessibility brokers or silently substitute
// global keyboard/mouse injection. An unavailable capability always fails closed.
package computer

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"sync"
)

type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

type Helper struct {
	mu         sync.Mutex
	Foreground bool
	Notify     func(string, json.RawMessage)
}

func New(string) *Helper                     { return &Helper{} }
func (h *Helper) Close()                     {}
func (h *Helper) ConfigureForeground(v bool) { h.mu.Lock(); h.Foreground = v; h.mu.Unlock() }
func (h *Helper) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if method == "hello" {
		b, e := json.Marshal(map[string]any{"protocol": 1, "os": runtime.GOOS, "pid": os.Getpid(), "available": false, "implementation": "go-capability-boundary", "reason": "OS-wide accessibility automation is not included in this chat-only Go edition. Use the isolated Go/CDP browser controls. No Python, PowerShell or Swift helper is launched.", "browserControl": "go-cdp", "globalInput": false})
		return b, e
	}
	return nil, &Error{Code: -32601, Message: "OS-wide native operation unavailable in this Go edition; no action was attempted"}
}
