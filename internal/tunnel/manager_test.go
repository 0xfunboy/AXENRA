package tunnel

import (
	"axenra.local/app/internal/store"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) (*Manager, Config) {
	t.Helper()
	st, e := store.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { st.Close() })
	m, e := New(st)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(m.Close)
	root := t.TempDir()
	exe := filepath.Join(root, "cloudflared-test")
	os.WriteFile(exe, []byte("#!/bin/sh\necho test-child\nexit 0\n"), 0700)
	cred := filepath.Join(root, "tunnel.json")
	os.WriteFile(cred, []byte(`{"AccountTag":"account","TunnelSecret":"fixture-not-a-real-secret-123456","TunnelID":"11111111-1111-4111-8111-111111111111"}`), 0600)
	return m, Config{Executable: exe, CredentialsFile: cred, Hostname: "tools.example.test"}
}
func TestToolsOnlyTunnelPreviewAndRevalidation(t *testing.T) {
	m, c := fixture(t)
	for _, u := range []string{"http://0.0.0.0:7332", "https://127.0.0.1:7332", "http://127.0.0.1:7332/v1", "http://user@127.0.0.1:7332"} {
		if m.SetEndpoint(u) == nil {
			t.Fatal(u)
		}
	}
	if e := m.SetEndpoint("http://127.0.0.1:7332"); e != nil {
		t.Fatal(e)
	}
	p, e := m.Preview(c)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(p.YAML, "http_status:404") || strings.Contains(p.YAML, "7331") || strings.Contains(p.YAML, "fixture-not") {
		t.Fatal(p)
	}
	if _, e = m.Apply(c, "wrong"); e == nil {
		t.Fatal("unreviewed apply")
	}
	if _, e = m.Apply(c, p.Digest); e != nil {
		t.Fatal(e)
	}
	os.WriteFile(c.Executable, []byte("changed"), 0700)
	if m.Start() == nil {
		t.Fatal("changed executable launched")
	}
	if m.Status().Reachability != "not_verified" {
		t.Fatal("invented reachability")
	}
}
func TestTunnelChildNotPublicProof(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture executable")
	}
	m, c := fixture(t)
	m.SetEndpoint("http://127.0.0.1:7332")
	p, _ := m.Preview(c)
	if _, e := m.Apply(c, p.Digest); e != nil {
		t.Fatal(e)
	}
	if e := m.Start(); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 100; i++ {
		s := m.Status()
		if s.State == "exited" {
			if s.Reachability != "not_verified" || !strings.Contains(s.Log, "test-child") {
				t.Fatal(s)
			}
			return
		}
		time.Sleep(time.Millisecond * 10)
	}
	t.Fatal("child did not exit")
}
func TestTunnelHostnameInjectionRefused(t *testing.T) {
	m, c := fixture(t)
	m.SetEndpoint("http://127.0.0.1:7332")
	for _, host := range []string{"*.example.com", "a.com\ningress: []", "localhost", "https://tools.example.com"} {
		c.Hostname = host
		if _, e := m.Preview(c); e == nil {
			t.Fatal(host)
		}
	}
}

func TestEnsureOnlyRecoversReviewedAutoStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX child fixture")
	}
	m, c := fixture(t)
	if e := m.EnsureAuto(); e != nil {
		t.Fatal(e)
	}
	if m.Readiness()["mcpListener"] != "not_started" {
		t.Fatal(m.Readiness())
	}
	m.SetEndpoint("http://127.0.0.1:7332")
	p, _ := m.Preview(c)
	m.Apply(c, p.Digest)
	if e := m.EnsureAuto(); e != nil {
		t.Fatal(e)
	}
	if m.Status().PID != 0 {
		t.Fatal("unapproved autostart")
	}
	c.AutoStart = true
	p, _ = m.Preview(c)
	if _, e := m.Apply(c, p.Digest); e != nil {
		t.Fatal(e)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if e := m.EnsureAuto(); e != nil {
			t.Fatal(e)
		}
		for i := 0; i < 100 && m.Status().State != "exited"; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		if m.Status().State != "exited" {
			t.Fatal(m.Status())
		}
	}
	if m.Readiness()["publicReachability"] != "not_verified" {
		t.Fatal(m.Readiness())
	}
}
