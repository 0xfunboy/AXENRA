package rfbclient

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"
)

type duplex struct {
	r *bytes.Reader
	w bytes.Buffer
}

func (d *duplex) Read(p []byte) (int, error)  { return d.r.Read(p) }
func (d *duplex) Write(p []byte) (int, error) { return d.w.Write(p) }
func (d *duplex) Close() error                { return nil }
func initial(w, h uint16) []byte {
	b := append([]byte("RFB 003.008\n"), 1, 1, 0, 0, 0, 0)
	init := make([]byte, 24)
	binary.BigEndian.PutUint16(init, w)
	binary.BigEndian.PutUint16(init[2:], h)
	return append(b, init...)
}
func rect(x, y, w, h uint16, enc int32, data []byte) []byte {
	b := []byte{0, 0, 0, 1}
	v := make([]byte, 12)
	for i, n := range []uint16{x, y, w, h} {
		binary.BigEndian.PutUint16(v[i*2:], n)
	}
	binary.BigEndian.PutUint32(v[8:], uint32(enc))
	return append(append(b, v...), data...)
}
func TestRawFrameAndInput(t *testing.T) {
	d := &duplex{r: bytes.NewReader(append(initial(2, 1), rect(0, 0, 2, 1, 0, []byte{1, 2, 3, 0, 4, 5, 6, 0})...))}
	c := New(d)
	if e := c.Handshake(); e != nil {
		t.Fatal(e)
	}
	f, e := c.Next()
	if e != nil || !bytes.Equal(f.RGBA, []byte{1, 2, 3, 255, 4, 5, 6, 255}) {
		t.Fatal(e, f)
	}
	if e = c.Pointer(2, 0, 0); e == nil {
		t.Fatal("bad coordinate accepted")
	}
	if e = c.Pointer(1, 0, 1); e != nil {
		t.Fatal(e)
	}
	if e = c.Key(65, true); e != nil {
		t.Fatal(e)
	}
}
func TestBoundsAndUnknownEncoding(t *testing.T) {
	for _, b := range [][]byte{rect(2, 0, 1, 1, 0, nil), rect(0, 0, 1, 1, 999, nil), rect(0, 0, 5000, 1, -223, nil), rect(0, 0, 1, 1, 0, []byte{1})} {
		d := &duplex{r: bytes.NewReader(append(initial(2, 1), b...))}
		c := New(d)
		if e := c.Handshake(); e != nil {
			t.Fatal(e)
		}
		if _, e := c.Next(); e == nil {
			t.Fatal("malformed update accepted")
		}
	}
}
func TestResize(t *testing.T) {
	b := append(initial(2, 1), rect(0, 0, 3, 2, -223, nil)...)
	c := New(&duplex{r: bytes.NewReader(b)})
	if e := c.Handshake(); e != nil {
		t.Fatal(e)
	}
	f, e := c.Next()
	if e != nil || f.Width != 3 || len(f.RGBA) != 24 {
		t.Fatal(e, f)
	}
}
func TestHandshakeLimits(t *testing.T) {
	for _, b := range [][]byte{initial(0, 0), initial(5000, 1), []byte("RFB 003.003\n"), []byte("RFB 003.008\n\x00")} {
		c := New(&duplex{r: bytes.NewReader(b)})
		if e := c.Handshake(); e == nil {
			t.Fatal("invalid handshake accepted")
		}
	}
}
func TestClipboardDiscarded(t *testing.T) {
	b := append(initial(1, 1), 3, 0, 0, 0, 0, 0, 0, 3, 's', 'e', 'c')
	b = append(b, rect(0, 0, 1, 1, 0, []byte{1, 1, 1, 0})...)
	c := New(&duplex{r: bytes.NewReader(b)})
	if e := c.Handshake(); e != nil {
		t.Fatal(e)
	}
	if _, e := c.Next(); e != nil {
		t.Fatal(e)
	}
	if _, e := c.Next(); e != io.EOF {
		t.Fatal(e)
	}
}
func TestKeySym(t *testing.T) {
	for _, k := range []string{"a", "Enter", "Control", "F12", "€"} {
		if _, ok := KeySym(k); !ok {
			t.Fatal(k)
		}
	}
	if _, ok := KeySym("Unidentified"); ok {
		t.Fatal("unknown accepted")
	}
}
