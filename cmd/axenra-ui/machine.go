//go:build js && wasm

package main

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"sync"
	"syscall/js"
	"time"

	"axenra.local/app/internal/rfbclient"
)

// wsIO is a bounded binary adapter. It never carries shell commands or clipboard
// contents. Browser events do not block on Go readers.
type wsIO struct {
	ws        js.Value
	mu        sync.Mutex
	pending   int
	current   []byte
	input     chan []byte
	ready     chan struct{}
	done      chan struct{}
	once      sync.Once
	opened    sync.Once
	callbacks []js.Func
}

func connectWS(address string) (*wsIO, error) {
	w := &wsIO{input: make(chan []byte, 256), ready: make(chan struct{}), done: make(chan struct{})}
	w.ws = js.Global().Get("WebSocket").New(address)
	w.ws.Set("binaryType", "arraybuffer")
	bind := func(name string, fn func(js.Value)) {
		f := js.FuncOf(func(this js.Value, args []js.Value) any {
			if len(args) > 0 {
				fn(args[0])
			}
			return nil
		})
		w.callbacks = append(w.callbacks, f)
		w.ws.Set(name, f)
	}
	bind("onopen", func(js.Value) { w.opened.Do(func() { close(w.ready) }) })
	bind("onmessage", func(e js.Value) {
		data := e.Get("data")
		if !data.InstanceOf(js.Global().Get("ArrayBuffer")) {
			go w.Close()
			return
		}
		view := js.Global().Get("Uint8Array").New(data)
		n := view.Get("byteLength").Int()
		w.mu.Lock()
		if n > 40<<20 || w.pending+n > 40<<20 {
			w.mu.Unlock()
			go w.Close()
			return
		}
		w.pending += n
		w.mu.Unlock()
		b := make([]byte, n)
		js.CopyBytesToGo(b, view)
		select {
		case w.input <- b:
		default:
			go w.Close()
		}
	})
	bind("onerror", func(js.Value) { go w.Close() })
	bind("onclose", func(js.Value) { go w.Close() })
	select {
	case <-w.ready:
		return w, nil
	case <-w.done:
		return nil, errors.New("Authenticated machine stream refused")
	case <-time.After(15 * time.Second):
		_ = w.Close()
		return nil, errors.New("Machine stream connection timeout")
	}
}
func (w *wsIO) Read(p []byte) (int, error) {
	for len(w.current) == 0 {
		select {
		case <-w.done:
			return 0, io.EOF
		case w.current = <-w.input:
		}
	}
	n := copy(p, w.current)
	w.current = w.current[n:]
	w.mu.Lock()
	w.pending -= n
	w.mu.Unlock()
	return n, nil
}
func (w *wsIO) Write(p []byte) (n int, e error) {
	defer func() {
		if r := recover(); r != nil {
			n = 0
			e = errors.New("Machine stream is closed")
		}
	}()
	select {
	case <-w.done:
		return 0, io.ErrClosedPipe
	default:
	}
	if w.ws.Get("readyState").Int() != 1 || w.ws.Get("bufferedAmount").Int() > 1<<20 {
		return 0, errors.New("Machine stream write budget exceeded")
	}
	b := js.Global().Get("Uint8Array").New(len(p))
	js.CopyBytesToJS(b, p)
	w.ws.Call("send", b)
	return len(p), nil
}
func (w *wsIO) Close() error {
	w.once.Do(func() {
		close(w.done)
		for _, name := range []string{"onopen", "onmessage", "onerror", "onclose"} {
			w.ws.Set(name, js.Null())
		}
		w.ws.Call("close")
		for _, f := range w.callbacks {
			f.Release()
		}
	})
	return nil
}

type machineInput struct {
	kind    string
	x, y    int
	buttons byte
	sym     uint32
	down    bool
}
type machineConnection struct {
	client      *rfbclient.Client
	stream      *wsIO
	session     string
	interactive bool
	queue       chan machineInput
	buttons     byte
	lastMove    time.Time
	keys        map[uint32]bool
}

var machine *machineConnection
var machineEpoch uint64

func disconnectMachine() {
	machineEpoch++
	if machine != nil {
		_ = machine.client.Close()
		machine = nil
	}
	setText("machine-status", "Disconnected · no desktop input authorized")
	hide("machine-canvas", true)
	hide("machine-empty", false)
}
func startMachine(interactive bool) error {
	sid := value("desktop-session")
	if sid == "" {
		return errors.New("Select a registered desktop binding")
	}
	if interactive && !confirm("Grant keyboard and pointer control to this dedicated desktop for up to 15 minutes? Clipboard stays disabled. This does not grant ChatGPT desktop access.") {
		return nil
	}
	disconnectMachine()
	epoch := machineEpoch
	var ticket object
	if e := api("POST", "/v1/machines/ticket", object{"session": sid, "interactive": interactive, "acknowledge": interactive}, &ticket); e != nil {
		return e
	}
	if epoch != machineEpoch {
		return errors.New("Viewer selection changed")
	}
	loc := js.Global().Get("location")
	proto := "ws://"
	if loc.Get("protocol").String() == "https:" {
		proto = "wss://"
	}
	stream, e := connectWS(proto + loc.Get("host").String() + str(ticket, "path") + "?ticket=" + url.QueryEscape(str(ticket, "ticket")))
	if e != nil {
		return e
	}
	if epoch != machineEpoch {
		_ = stream.Close()
		return nil
	}
	c := &machineConnection{client: rfbclient.New(stream), stream: stream, session: sid, interactive: interactive, queue: make(chan machineInput, 64), keys: map[uint32]bool{}}
	machine = c
	timeout := time.AfterFunc(15*time.Second, func() { _ = stream.Close() })
	e = c.client.Handshake()
	timeout.Stop()
	if e != nil {
		if machine == c {
			disconnectMachine()
		}
		return e
	}
	if machine != c {
		_ = c.client.Close()
		return nil
	}
	mode := "View only"
	if interactive {
		mode = "Human input lease · clipboard disabled"
	}
	setText("machine-status", mode+" / "+sid)
	hide("machine-empty", true)
	hide("machine-canvas", false)
	go func() {
		for {
			select {
			case <-stream.done:
				return
			case v := <-c.queue:
				var e error
				if v.kind == "pointer" {
					e = c.client.Pointer(v.x, v.y, v.buttons)
				} else {
					e = c.client.Key(v.sym, v.down)
				}
				if e != nil {
					_ = stream.Close()
					return
				}
			}
		}
	}()
	go func() {
		frames := 0
		started := time.Now()
		for {
			f, e := c.client.Next()
			if e != nil {
				if machine == c {
					disconnectMachine()
					notify("Machine view closed: "+e.Error(), true)
				}
				return
			}
			if machine != c {
				return
			}
			canvas := el("machine-canvas")
			canvas.Set("width", f.Width)
			canvas.Set("height", f.Height)
			data := js.Global().Get("Uint8ClampedArray").New(len(f.RGBA))
			js.CopyBytesToJS(data, f.RGBA)
			img := js.Global().Get("ImageData").New(data, f.Width, f.Height)
			canvas.Call("getContext", "2d").Call("putImageData", img, 0, 0)
			frames++
			setText("machine-frame-status", fmt.Sprintf("%d × %d · %.1f updates/s · Raw RFB · %s", f.Width, f.Height, float64(frames)/time.Since(started).Seconds(), time.Now().Format("15:04:05")))
			time.Sleep(100 * time.Millisecond)
			for doc.Get("hidden").Bool() || activePane != "machines" {
				select {
				case <-stream.done:
					return
				case <-time.After(250 * time.Millisecond):
				}
			}
			if e = c.client.Request(true); e != nil {
				_ = stream.Close()
				return
			}
		}
	}()
	return nil
}
func queueMachine(c *machineConnection, in machineInput) {
	if c == nil || machine != c || !c.interactive {
		return
	}
	select {
	case c.queue <- in:
	default:
		disconnectMachine()
		notify("Input queue exceeded its budget; viewer disconnected instead of dropping key events", true)
	}
}
func renderMachineSessions() {
	old := value("desktop-session")
	el("desktop-session").Set("textContent", "")
	appendTo(el("desktop-session"), "option", "Choose workspace").Set("value", "")
	for _, s := range sessions {
		o := appendTo(el("desktop-session"), "option", str(s, "name")+" / "+str(s, "id"))
		o.Set("value", str(s, "id"))
	}
	setValue("desktop-session", old)
}
func machinesList() error {
	var out object
	if e := api("GET", "/v1/machines", nil, &out); e != nil {
		return e
	}
	clear("machine-list")
	for _, m := range arr(out["machines"]) {
		m := m
		n := appendTo(el("machine-list"), "article", "")
		n.Set("className", "machine-card")
		top := appendTo(n, "div", "")
		top.Set("className", "card-heading")
		appendTo(top, "h3", str(m, "name"))
		b := appendTo(top, "span", str(m, "state"))
		b.Set("className", "badge")
		appendTo(n, "p", str(m, "kind")+" / "+str(m, "instanceId"))
		if str(m, "kind") == "local" {
			appendTo(n, "small", fmt.Sprintf("%s / %s · %.0f logical CPUs · %.1f MiB Go heap", str(m, "os"), str(m, "arch"), number(m, "logicalCPUs"), number(m, "goHeapBytes")/(1<<20)))
			appendTo(n, "small", "Process memory, not total host utilization.")
		} else {
			appendTo(n, "small", str(m, "telemetry"))
			dynamicButton(n, "Connect SSH", func() error {
				var result any
				e := api("POST", "/v1/hosts/connect", object{"id": m["id"]}, &result)
				if e == nil {
					e = machinesList()
				}
				return e
			})
		}
	}
	for _, b := range arr(out["desktops"]) {
		n := appendTo(el("machine-list"), "article", "")
		n.Set("className", "machine-card")
		appendTo(n, "h3", "Dedicated desktop / "+str(b, "session"))
		appendTo(n, "p", str(b, "address"))
		appendTo(n, "small", "Bound configuration. Reachability is checked only when you open the viewer.")
	}
	return nil
}
func initMachineUI() {
	button("reload-machines", machinesList)
	button("bind-desktop", func() error {
		if value("desktop-session") == "" {
			return errors.New("Select a registered workspace first")
		}
		el("desktop-dialog").Call("setAttribute", "data-session", value("desktop-session"))
		setText("desktop-error", "")
		el("desktop-ack").Set("checked", false)
		el("desktop-dialog").Call("showModal")
		return nil
	})
	button("desktop-dialog-close", func() error { el("desktop-dialog").Call("close"); return nil })
	button("desktop-bind-apply", func() (err error) {
		setText("desktop-error", "")
		defer func() {
			if err != nil {
				setText("desktop-error", err.Error())
			}
		}()
		sid := el("desktop-dialog").Call("getAttribute", "data-session").String()
		if e := api("PUT", "/v1/machines/desktops", object{"session": sid, "address": value("desktop-address"), "dedicated": el("desktop-ack").Get("checked").Bool()}, nil); e != nil {
			return e
		}
		el("desktop-dialog").Call("close")
		return machinesList()
	})
	button("machine-view", func() error { return startMachine(false) })
	button("machine-control", func() error { return startMachine(true) })
	button("machine-disconnect", func() error { disconnectMachine(); return nil })
	button("machine-revoke", func() error {
		e := api("POST", "/v1/machines/revoke", object{"session": value("desktop-session")}, nil)
		disconnectMachine()
		return e
	})
	button("machine-unbind", func() error {
		if !confirm("Remove this desktop binding and revoke all of its viewers?") {
			return nil
		}
		e := api("DELETE", "/v1/machines/desktops?session="+url.QueryEscape(value("desktop-session")), nil, nil)
		disconnectMachine()
		if e == nil {
			e = machinesList()
		}
		return e
	})
	onValue(el("desktop-session"), "change", func(js.Value) { disconnectMachine() })
	canvas := el("machine-canvas")
	onValue(canvas, "contextmenu", func(e js.Value) { e.Call("preventDefault") })
	for _, name := range []string{"pointerdown", "pointerup", "pointermove"} {
		name := name
		onValue(canvas, name, func(e js.Value) {
			c := machine
			if c == nil || !c.interactive {
				return
			}
			e.Call("preventDefault")
			canvas.Call("focus")
			if name == "pointerdown" {
				canvas.Call("setPointerCapture", e.Get("pointerId"))
			}
			if name == "pointermove" && time.Since(c.lastMove) < 30*time.Millisecond {
				return
			}
			c.lastMove = time.Now()
			r := canvas.Call("getBoundingClientRect")
			x, y := int((e.Get("clientX").Float()-r.Get("left").Float())*canvas.Get("width").Float()/r.Get("width").Float()), int((e.Get("clientY").Float()-r.Get("top").Float())*canvas.Get("height").Float()/r.Get("height").Float())
			if x < 0 {
				x = 0
			}
			if y < 0 {
				y = 0
			}
			if x >= canvas.Get("width").Int() {
				x = canvas.Get("width").Int() - 1
			}
			if y >= canvas.Get("height").Int() {
				y = canvas.Get("height").Int() - 1
			}
			buttons := e.Get("buttons").Int()
			c.buttons = byte((buttons & 1) | ((buttons & 2) << 1) | ((buttons & 4) >> 1))
			queueMachine(c, machineInput{kind: "pointer", x: x, y: y, buttons: c.buttons})
		})
	}
	for _, name := range []string{"keydown", "keyup"} {
		name := name
		onValue(canvas, name, func(e js.Value) {
			c := machine
			if c == nil || !c.interactive {
				return
			}
			sym, ok := rfbclient.KeySym(e.Get("key").String())
			if !ok {
				return
			}
			e.Call("preventDefault")
			down := name == "keydown"
			if down {
				c.keys[sym] = true
			} else {
				delete(c.keys, sym)
			}
			queueMachine(c, machineInput{kind: "key", sym: sym, down: down})
		})
	}
	onValue(canvas, "blur", func(js.Value) {
		c := machine
		if c == nil {
			return
		}
		for k := range c.keys {
			queueMachine(c, machineInput{kind: "key", sym: k, down: false})
		}
		c.keys = map[uint32]bool{}
	})
	onValue(canvas, "wheel", func(e js.Value) {
		c := machine
		if c == nil || !c.interactive {
			return
		}
		e.Call("preventDefault")
		r := canvas.Call("getBoundingClientRect")
		x, y := int((e.Get("clientX").Float()-r.Get("left").Float())*canvas.Get("width").Float()/r.Get("width").Float()), int((e.Get("clientY").Float()-r.Get("top").Float())*canvas.Get("height").Float()/r.Get("height").Float())
		mask := byte(8)
		if e.Get("deltaY").Float() > 0 {
			mask = 16
		}
		queueMachine(c, machineInput{kind: "pointer", x: x, y: y, buttons: mask})
		queueMachine(c, machineInput{kind: "pointer", x: x, y: y})
	})
}
