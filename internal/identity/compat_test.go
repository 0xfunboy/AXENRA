package identity

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestHeaderAliasesNeverDiscardConflictingPins(t *testing.T) {
	h := http.Header{}
	SetHeader(h, "Expected-Instance", "one")
	v, e := Header(h, "Expected-Instance")
	if e != nil || v != "one" {
		t.Fatal(v, e)
	}
	h.Set("X-Svolo-Expected-Instance", "other")
	if _, e = Header(h, "Expected-Instance"); e == nil {
		t.Fatal("conflicting pin ignored")
	}
	h.Del("X-AXENRA-Expected-Instance")
	v, e = Header(h, "Expected-Instance")
	if e != nil || v != "other" {
		t.Fatal(v, e)
	}
}
func TestDataRootReusesExistingRegistry(t *testing.T) {
	base := t.TempDir()
	if DataRoot(base) != filepath.Join(base, Slug) {
		t.Fatal("new default")
	}
	old := filepath.Join(base, "svolo-go")
	os.MkdirAll(old, 0700)
	os.WriteFile(filepath.Join(old, "auth.token"), []byte("fixture"), 0600)
	if DataRoot(base) != old {
		t.Fatal("would create duplicate controller")
	}
	next := filepath.Join(base, Slug)
	os.Mkdir(next, 0700)
	os.WriteFile(filepath.Join(next, "config.json"), []byte("{}"), 0600)
	if DataRoot(base) != next {
		t.Fatal("explicit new registry not selected")
	}
}
func TestLegacyEnvironmentIsFallbackOnly(t *testing.T) {
	t.Setenv("SVOLO_UNIT_TEST", "old")
	os.Unsetenv("AXENRA_UNIT_TEST")
	if Env("AXENRA_UNIT_TEST") != "old" {
		t.Fatal("legacy lost")
	}
	t.Setenv("AXENRA_UNIT_TEST", "new")
	if Env("AXENRA_UNIT_TEST") != "new" {
		t.Fatal("new value not preferred")
	}
}
