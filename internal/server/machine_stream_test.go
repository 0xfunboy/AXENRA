package server

import (
	"axenra.local/app/internal/rfbclient"
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// This fixture is a real TCP RFB 3.8 server, not an OS desktop. It produces a
// deterministic two-pixel framebuffer and records forwarded input bytes.
func rfbPeer(t *testing.T) (string, <-chan byte) {
	t.Helper()
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	done := make(chan struct{})
	inputs := make(chan byte, 16)
	t.Cleanup(func() { ln.Close(); <-done })
	go func() {
		defer close(done)
		c, e := ln.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(8 * time.Second))
		read := func(n int) []byte {
			b := make([]byte, n)
			if _, e := io.ReadFull(c, b); e != nil {
				return nil
			}
			return b
		}
		c.Write([]byte("RFB 003.008\n"))
		if read(12) == nil {
			return
		}
		c.Write([]byte{1, 1})
		if read(1) == nil {
			return
		}
		c.Write([]byte{0, 0, 0, 0})
		if read(1) == nil {
			return
		}
		init := make([]byte, 24)
		binary.BigEndian.PutUint16(init, 2)
		binary.BigEndian.PutUint16(init[2:], 1)
		init[4] = 32
		init[5] = 24
		init[7] = 1
		c.Write(init)
		for {
			v := read(1)
			if v == nil {
				return
			}
			switch v[0] {
			case 0:
				if read(19) == nil {
					return
				}
			case 2:
				h := read(3)
				if h == nil {
					return
				}
				if read(int(binary.BigEndian.Uint16(h[1:]))*4) == nil {
					return
				}
			case 3:
				if read(9) == nil {
					return
				}
				frame := []byte{0, 0, 0, 1, 0, 0, 0, 0, 0, 2, 0, 1, 0, 0, 0, 0, 10, 20, 30, 0, 40, 50, 60, 0}
				c.Write(frame)
			case 4:
				if read(7) == nil {
					return
				}
				inputs <- 4
			case 5:
				if read(5) == nil {
					return
				}
				inputs <- 5
			default:
				inputs <- v[0]
				return
			}
		}
	}()
	return ln.Addr().String(), inputs
}

type wsTestClient struct {
	net.Conn
	r   *bufio.Reader
	buf []byte
	mu  sync.Mutex
}

func (w *wsTestClient) Read(p []byte) (int, error) {
	for len(w.buf) == 0 {
		h := make([]byte, 2)
		if _, e := io.ReadFull(w.r, h); e != nil {
			return 0, e
		}
		if h[0]&15 == 8 {
			return 0, io.EOF
		}
		n := int(h[1] & 127)
		if n == 126 {
			v := make([]byte, 2)
			if _, e := io.ReadFull(w.r, v); e != nil {
				return 0, e
			}
			n = int(binary.BigEndian.Uint16(v))
		} else if n == 127 {
			v := make([]byte, 8)
			if _, e := io.ReadFull(w.r, v); e != nil {
				return 0, e
			}
			n = int(binary.BigEndian.Uint64(v))
		}
		if n > 4<<20 {
			return 0, fmt.Errorf("frame budget")
		}
		w.buf = make([]byte, n)
		if _, e := io.ReadFull(w.r, w.buf); e != nil {
			return 0, e
		}
	}
	n := copy(p, w.buf)
	w.buf = w.buf[n:]
	return n, nil
}
func (w *wsTestClient) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(p) > 125 {
		return 0, fmt.Errorf("fixture writes limited to125 bytes")
	}
	h := []byte{130, 128 | byte(len(p)), 1, 2, 3, 4}
	for i, v := range p {
		h = append(h, v^byte(i%4+1))
	}
	_, e := w.Conn.Write(h)
	if e != nil {
		return 0, e
	}
	return len(p), nil
}
func dialView(t *testing.T, base, token, ticket, origin string) (*wsTestClient, int) {
	t.Helper()
	addr := strings.TrimPrefix(base, "http://")
	c, e := net.DialTimeout("tcp", addr, time.Second)
	if e != nil {
		t.Fatal(e)
	}
	_ = c.SetDeadline(time.Now().Add(6 * time.Second))
	fmt.Fprintf(c, "GET /v1/machines/stream?ticket=%s HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nAuthorization: Bearer %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: MDEyMzQ1Njc4OWFiY2RlZg==\r\n\r\n", ticket, addr, origin, token)
	r := bufio.NewReader(c)
	resp, e := http.ReadResponse(r, nil)
	if e != nil {
		c.Close()
		t.Fatal(e)
	}
	if resp.StatusCode != 101 {
		resp.Body.Close()
		c.Close()
		return nil, resp.StatusCode
	}
	return &wsTestClient{Conn: c, r: r}, resp.StatusCode
}
func TestMachineHTTPWebSocketRFBAndServerInputEnforcement(t *testing.T) {
	for _, interactive := range []bool{false, true} {
		t.Run(fmt.Sprintf("interactive_%v", interactive), func(t *testing.T) {
			s, h, _ := setup(t)
			addr, inputs := rfbPeer(t)
			code, out, _ := request(t, s, h, "PUT", "/v1/machines/desktops", s.Token, map[string]any{"session": "one", "address": addr, "dedicated": true}, nil)
			if code != 200 {
				t.Fatal(code, out)
			}
			code, out, _ = request(t, s, h, "POST", "/v1/machines/ticket", s.Token, map[string]any{"session": "one", "interactive": interactive, "acknowledge": interactive}, nil)
			if code != 200 {
				t.Fatal(code, out)
			}
			ticket := out["ticket"].(string)
			if _, code = dialView(t, h.URL, s.Token, ticket, "http://evil.example"); code != 403 {
				t.Fatal("foreign origin accepted", code)
			}
			ws, code := dialView(t, h.URL, s.Token, ticket, h.URL)
			if code != 101 {
				t.Fatal(code)
			}
			defer ws.Close()
			c := rfbclient.New(ws)
			if e := c.Handshake(); e != nil {
				t.Fatal(e)
			}
			f, e := c.Next()
			if e != nil || f.Width != 2 || f.Height != 1 || len(f.RGBA) != 8 || f.RGBA[0] != 10 || f.RGBA[3] != 255 {
				t.Fatal(f, e)
			}
			if _, code = dialView(t, h.URL, s.Token, ticket, h.URL); code != 401 {
				t.Fatal("replayed stream ticket accepted", code)
			}
			if e = c.Pointer(1, 0, 1); e != nil {
				t.Fatal(e)
			}
			if interactive {
				select {
				case got := <-inputs:
					if got != 5 {
						t.Fatal(got)
					}
				case <-time.After(time.Second):
					t.Fatal("authorized input missing")
				}
				request(t, s, h, "POST", "/v1/machines/revoke", s.Token, map[string]any{"session": "one"}, nil)
				_ = c.Key(65, true)
			}
			if _, e = c.Next(); e == nil {
				t.Fatal("revoked or read-only input did not close stream")
			}
			select {
			case tag := <-inputs:
				t.Fatal("unauthorized input reached desktop", tag)
			case <-time.After(50 * time.Millisecond):
			}
		})
	}
}
