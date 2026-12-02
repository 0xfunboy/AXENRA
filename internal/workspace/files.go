package workspace

import (
	"axenra.local/app/internal/store"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

var ErrRevision = errors.New("file revision changed; reload or merge before saving")
var fileLocks sync.Map

func fileLock(path string) *sync.Mutex {
	v, _ := fileLocks.LoadOrStore(path, &sync.Mutex{})
	return v.(*sync.Mutex)
}

type TextFile struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	Revision string `json:"revision"`
	Mode     uint32 `json:"mode"`
	Size     int    `json:"size"`
}

func revision(b []byte, mode os.FileMode) string {
	h := sha256.New()
	h.Write([]byte{byte(mode.Perm() >> 8), byte(mode.Perm())})
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}
func (w Workspace) Text(rel string) (TextFile, error) {
	p, e := w.Path(rel, false)
	if e != nil {
		return TextFile{}, e
	}
	l := fileLock(p)
	l.Lock()
	defer l.Unlock()
	return w.text(rel)
}
func (w Workspace) text(rel string) (TextFile, error) {
	p, e := w.Path(rel, false)
	if e != nil {
		return TextFile{}, e
	}
	info, e := os.Stat(p)
	if e != nil {
		return TextFile{}, e
	}
	s, e := w.Read(rel, 2<<20)
	if e != nil {
		return TextFile{}, e
	}
	if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
		return TextFile{}, errors.New("binary or invalid UTF-8 file; use verified transfers")
	}
	return TextFile{Path: rel, Content: s, Revision: revision([]byte(s), info.Mode()), Mode: uint32(info.Mode().Perm()), Size: len(s)}, nil
}

// Save implements compare-and-swap among cooperating writers. It is not an OS sandbox.
func (w Workspace) Save(rel, content, expected string) (TextFile, error) {
	if expected == "" {
		return TextFile{}, errors.New("expectedRevision required; use missing for a new file")
	}
	if len(content) > 2<<20 || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return TextFile{}, errors.New("text exceeds budget or contains binary data")
	}
	p, e := w.Path(rel, true)
	if e != nil {
		return TextFile{}, e
	}
	if p == w.Root {
		return TextFile{}, errors.New("cannot replace root")
	}
	l := fileLock(p)
	l.Lock()
	defer l.Unlock()
	current, e := w.text(rel)
	mode := os.FileMode(0644)
	if os.IsNotExist(e) {
		if expected != "missing" {
			return TextFile{}, ErrRevision
		}
	} else if e != nil {
		return TextFile{}, e
	} else {
		if expected != current.Revision {
			return current, ErrRevision
		}
		mode = os.FileMode(current.Mode)
	}
	if _, e = w.Path(rel, true); e != nil {
		return TextFile{}, e
	}
	if e = store.Atomic(p, []byte(content), mode.Perm()); e != nil {
		return TextFile{}, e
	}
	return w.text(rel)
}

type Page struct {
	Entries []Entry `json:"entries"`
	Next    string  `json:"next,omitempty"`
	Path    string  `json:"path"`
}

func (w Workspace) ListPage(rel, after string, limit int) (Page, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	p, e := w.Path(rel, false)
	if e != nil {
		return Page{}, e
	}
	f, e := os.Open(p)
	if e != nil {
		return Page{}, e
	}
	defer f.Close()
	entries, e := f.ReadDir(50001)
	if e != nil && !errors.Is(e, io.EOF) && len(entries) == 0 {
		return Page{}, e
	}
	if len(entries) > 50000 {
		return Page{}, errors.New("directory entry budget exceeded")
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	out := Page{Path: rel, Entries: []Entry{}}
	for _, d := range entries {
		if d.Name() <= after {
			continue
		}
		if len(out.Entries) == limit {
			out.Next = out.Entries[len(out.Entries)-1].Name
			break
		}
		info, e := d.Info()
		if e != nil {
			continue
		}
		out.Entries = append(out.Entries, Entry{Name: d.Name(), Dir: d.IsDir(), Size: info.Size(), Modified: info.ModTime()})
	}
	return out, nil
}
func (w Workspace) Mkdir(rel string) error {
	p, e := w.Path(rel, true)
	if e != nil {
		return e
	}
	return os.Mkdir(p, 0755)
}
func (w Workspace) Rename(old, new, expected string) error {
	src, e := w.Path(old, false)
	if e != nil {
		return e
	}
	dst, e := w.Path(new, true)
	if e != nil {
		return e
	}
	if src == w.Root || dst == w.Root {
		return errors.New("root rename refused")
	}
	if src == dst {
		return nil
	}
	first, second := src, dst
	if first > second {
		first, second = second, first
	}
	l, l2 := fileLock(first), fileLock(second)
	l.Lock()
	defer l.Unlock()
	l2.Lock()
	defer l2.Unlock()
	f, e := w.text(old)
	if e != nil {
		return e
	}
	if f.Revision != expected {
		return ErrRevision
	}
	if _, e = os.Lstat(dst); !os.IsNotExist(e) {
		return errors.New("destination exists")
	}
	if filepath.Dir(src) != filepath.Dir(dst) {
		if _, e = os.Stat(filepath.Dir(dst)); e != nil {
			return e
		}
	}
	return os.Rename(src, dst)
}

// LockDocument serializes an already confined absolute path with editor saves.
// Callers must validate the path and must not recursively call Text/Save.
func LockDocument(path string) func() { l := fileLock(path); l.Lock(); return l.Unlock }
