package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestEditorRevisionAndMode(t *testing.T) {
	w, e := Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(w.Root, "run.sh")
	os.WriteFile(p, []byte("#!/bin/sh\necho old\n"), 0755)
	f, e := w.Text("run.sh")
	if e != nil {
		t.Fatal(e)
	}
	g, e := w.Save("run.sh", "#!/bin/sh\necho new\n", f.Revision)
	if e != nil {
		t.Fatal(e)
	}
	if g.Mode != 0755 || g.Revision == f.Revision {
		t.Fatal(g)
	}
	if _, e = w.Save("run.sh", "stale", f.Revision); !errors.Is(e, ErrRevision) {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "#!/bin/sh\necho new\n" {
		t.Fatal("stale save changed disk")
	}
}
func TestEmptyDirectoryPagination(t *testing.T) {
	w, _ := Open(t.TempDir())
	p, e := w.ListPage(".", "", 2)
	if e != nil || len(p.Entries) != 0 {
		t.Fatal(p, e)
	}
	for _, name := range []string{"c", "a", "b"} {
		os.WriteFile(filepath.Join(w.Root, name), nil, 0600)
	}
	p, e = w.ListPage(".", "", 2)
	if e != nil || p.Next != "b" || p.Entries[0].Name != "a" {
		t.Fatal(p, e)
	}
	p, e = w.ListPage(".", p.Next, 2)
	if e != nil || len(p.Entries) != 1 || p.Entries[0].Name != "c" || p.Next != "" {
		t.Fatal(p, e)
	}
}
func TestCreateConflictBinaryAndEscape(t *testing.T) {
	w, _ := Open(t.TempDir())
	f, e := w.Save("file", "hello", "missing")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = w.Save("file", "overwrite", "missing"); !errors.Is(e, ErrRevision) {
		t.Fatal(e)
	}
	if _, e = w.Save("file", "binary\x00", f.Revision); e == nil {
		t.Fatal("NUL accepted")
	}
	if _, e = w.Save("../outside", "bad", "missing"); e == nil {
		t.Fatal("traversal accepted")
	}
	outside := t.TempDir()
	if e = os.Symlink(outside, filepath.Join(w.Root, "link")); e == nil {
		if _, e = w.Save("link/out", "bad", "missing"); e == nil {
			t.Fatal("symlink escape")
		}
	}
}
func TestRenameRevisionNoOverwrite(t *testing.T) {
	w, _ := Open(t.TempDir())
	a, _ := w.Save("a", "A", "missing")
	w.Save("b", "B", "missing")
	if e := w.Rename("a", "b", a.Revision); e == nil {
		t.Fatal("overwrote b")
	}
	if e := w.Rename("a", "c", "wrong"); !errors.Is(e, ErrRevision) {
		t.Fatal(e)
	}
	if e := w.Rename("a", "c", a.Revision); e != nil {
		t.Fatal(e)
	}
	c, _ := w.Text("c")
	if c.Content != "A" {
		t.Fatal(c)
	}
}
