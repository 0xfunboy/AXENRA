// Package rfbclient implements the small RFB 3.8 subset used by AXENRA's
// authenticated machine view. It negotiates only Raw and DesktopSize, never
// clipboard, audio, file transfer or arbitrary server extensions.
package rfbclient

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"
)

const MaxPixels = 8 * 1024 * 1024
const MaxDimension = 4096

type Frame struct {
	Width, Height int
	RGBA          []byte
	Name          string
}
type Client struct {
	stream  io.ReadWriteCloser
	writeMu sync.Mutex
	mu      sync.Mutex
	frame   Frame
}

func New(stream io.ReadWriteCloser) *Client { return &Client{stream: stream} }
func exact(r io.Reader, n int) ([]byte, error) {
	if n < 0 || n > MaxPixels*4 {
		return nil, errors.New("RFB allocation budget exceeded")
	}
	b := make([]byte, n)
	_, e := io.ReadFull(r, b)
	return b, e
}
func (c *Client) write(b []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	for len(b) > 0 {
		n, e := c.stream.Write(b)
		if e != nil {
			return e
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}
func (c *Client) Close() error { return c.stream.Close() }
func (c *Client) Handshake() error {
	v, e := exact(c.stream, 12)
	if e != nil {
		return e
	}
	if string(v) != "RFB 003.008\n" {
		return errors.New("authenticated broker must speak RFB 3.8")
	}
	if e = c.write(v); e != nil {
		return e
	}
	n, e := exact(c.stream, 1)
	if e != nil {
		return e
	}
	if n[0] == 0 {
		return errors.New("RFB security negotiation refused")
	}
	types, e := exact(c.stream, int(n[0]))
	if e != nil {
		return e
	}
	none := false
	for _, v := range types {
		none = none || v == 1
	}
	if !none {
		return errors.New("broker's None-auth security channel unavailable")
	}
	if e = c.write([]byte{1}); e != nil {
		return e
	}
	status, e := exact(c.stream, 4)
	if e != nil {
		return e
	}
	if binary.BigEndian.Uint32(status) != 0 {
		return errors.New("broker authentication refused")
	}
	if e = c.write([]byte{1}); e != nil {
		return e
	}
	init, e := exact(c.stream, 24)
	if e != nil {
		return e
	}
	width, height := int(binary.BigEndian.Uint16(init)), int(binary.BigEndian.Uint16(init[2:]))
	if !validSize(width, height) {
		return errors.New("desktop dimensions exceed the viewer budget")
	}
	size := binary.BigEndian.Uint32(init[20:])
	if size > 64<<10 {
		return errors.New("desktop name too long")
	}
	name, e := exact(c.stream, int(size))
	if e != nil {
		return e
	}
	c.mu.Lock()
	c.frame = Frame{Width: width, Height: height, RGBA: make([]byte, width*height*4), Name: string(name)}
	c.mu.Unlock()
	// 32-bit truecolor, little-endian, RGB shifts 0/8/16 gives RGBA-friendly bytes.
	format := []byte{0, 0, 0, 0, 32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 0, 8, 16, 0, 0, 0}
	if e = c.write(format); e != nil {
		return e
	}
	enc := []byte{2, 0, 0, 2, 0, 0, 0, 0, 255, 255, 255, 33} // Raw=0, DesktopSize=-223
	if e = c.write(enc); e != nil {
		return e
	}
	return c.Request(false)
}
func validSize(w, h int) bool {
	return w > 0 && h > 0 && w <= MaxDimension && h <= MaxDimension && w*h <= MaxPixels
}
func (c *Client) Request(incremental bool) error {
	c.mu.Lock()
	w, h := c.frame.Width, c.frame.Height
	c.mu.Unlock()
	if !validSize(w, h) {
		return errors.New("viewer has not completed its handshake")
	}
	b := []byte{3, 0, 0, 0, 0, 0, byte(w >> 8), byte(w), byte(h >> 8), byte(h)}
	if incremental {
		b[1] = 1
	}
	return c.write(b)
}

// Next returns a complete bounded framebuffer. The caller controls cadence by
// issuing one Request after each update, providing backpressure while hidden.
func (c *Client) Next() (Frame, error) {
	for {
		tag, e := exact(c.stream, 1)
		if e != nil {
			return Frame{}, e
		}
		switch tag[0] {
		case 0:
			head, e := exact(c.stream, 3)
			if e != nil {
				return Frame{}, e
			}
			n := int(binary.BigEndian.Uint16(head[1:]))
			if n > 512 {
				return Frame{}, errors.New("too many framebuffer rectangles")
			}
			total := 0
			for i := 0; i < n; i++ {
				h, e := exact(c.stream, 12)
				if e != nil {
					return Frame{}, e
				}
				x, y, w, hgt := int(binary.BigEndian.Uint16(h)), int(binary.BigEndian.Uint16(h[2:])), int(binary.BigEndian.Uint16(h[4:])), int(binary.BigEndian.Uint16(h[6:]))
				enc := int32(binary.BigEndian.Uint32(h[8:]))
				if enc == -223 {
					if x != 0 || y != 0 || !validSize(w, hgt) {
						return Frame{}, errors.New("invalid DesktopSize update")
					}
					c.mu.Lock()
					c.frame.Width = w
					c.frame.Height = hgt
					c.frame.RGBA = make([]byte, w*hgt*4)
					c.mu.Unlock()
					continue
				}
				if enc != 0 {
					return Frame{}, fmt.Errorf("unnegotiated RFB encoding %d", enc)
				}
				c.mu.Lock()
				fw, fh := c.frame.Width, c.frame.Height
				c.mu.Unlock()
				if w < 1 || hgt < 1 || x+w > fw || y+hgt > fh {
					return Frame{}, errors.New("frame rectangle outside desktop")
				}
				total += w * hgt * 4
				if total > MaxPixels*4 {
					return Frame{}, errors.New("frame update exceeds byte budget")
				}
				data, e := exact(c.stream, w*hgt*4)
				if e != nil {
					return Frame{}, e
				}
				for a := 3; a < len(data); a += 4 {
					data[a] = 255
				}
				c.mu.Lock()
				for row := 0; row < hgt; row++ {
					dst := ((y+row)*fw + x) * 4
					copy(c.frame.RGBA[dst:dst+w*4], data[row*w*4:(row+1)*w*4])
				}
				c.mu.Unlock()
			}
			return c.Frame(), nil
		case 1:
			header, e := exact(c.stream, 5)
			if e != nil {
				return Frame{}, e
			}
			n := int(binary.BigEndian.Uint16(header[3:]))
			if _, e = exact(c.stream, n*6); e != nil {
				return Frame{}, e
			}
		case 2: // Bell, intentionally no browser audio or notification side effects.
		case 3:
			header, e := exact(c.stream, 7)
			if e != nil {
				return Frame{}, e
			}
			n := binary.BigEndian.Uint32(header[3:])
			if n > 1<<20 {
				return Frame{}, errors.New("clipboard byte budget exceeded")
			}
			if _, e = exact(c.stream, int(n)); e != nil {
				return Frame{}, e
			} // discard; never expose clipboard
		default:
			return Frame{}, fmt.Errorf("unsupported server message %d", tag[0])
		}
	}
}
func (c *Client) Frame() Frame {
	c.mu.Lock()
	defer c.mu.Unlock()
	f := c.frame
	f.RGBA = append([]byte(nil), f.RGBA...)
	return f
}
func (c *Client) Pointer(x, y int, buttons byte) error {
	c.mu.Lock()
	w, h := c.frame.Width, c.frame.Height
	c.mu.Unlock()
	if x < 0 || y < 0 || x >= w || y >= h || buttons > 31 {
		return errors.New("pointer outside framebuffer")
	}
	return c.write([]byte{5, buttons, byte(x >> 8), byte(x), byte(y >> 8), byte(y)})
}
func (c *Client) Key(sym uint32, down bool) error {
	v := byte(0)
	if down {
		v = 1
	}
	b := []byte{4, v, 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(b[4:], sym)
	return c.write(b)
}

// KeySym converts browser key names without evaluating script or sending a shell command.
func KeySym(key string) (uint32, bool) {
	names := map[string]uint32{"Backspace": 0xff08, "Tab": 0xff09, "Enter": 0xff0d, "Escape": 0xff1b, "Delete": 0xffff, "Home": 0xff50, "End": 0xff57, "PageUp": 0xff55, "PageDown": 0xff56, "ArrowLeft": 0xff51, "ArrowUp": 0xff52, "ArrowRight": 0xff53, "ArrowDown": 0xff54, "Insert": 0xff63, "Shift": 0xffe1, "Control": 0xffe3, "Alt": 0xffe9, "Meta": 0xffeb}
	if v, ok := names[key]; ok {
		return v, true
	}
	for i := 1; i <= 12; i++ {
		if key == fmt.Sprintf("F%d", i) {
			return uint32(0xffbd + i), true
		}
	}
	r := []rune(key)
	if len(r) != 1 {
		return 0, false
	}
	if r[0] <= 255 {
		return uint32(r[0]), true
	}
	return uint32(r[0]) | 0x01000000, true
}
