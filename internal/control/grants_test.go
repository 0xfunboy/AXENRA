package control

import (
	"axenra.local/app/internal/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGrantIsAttenuatedRevocableAndHashed(t *testing.T) {
	st, e := store.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer st.Close()
	r, e := New(st)
	if e != nil {
		t.Fatal(e)
	}
	g, token, e := r.Mint(Grant{Label: "test", Chats: []string{"chat"}, Actions: []string{"read", "ensure"}, Expires: time.Now().Add(time.Hour)})
	if e != nil {
		t.Fatal(e)
	}
	g.Chats[0] = "wrong"
	v, ok := r.Authenticate(token)
	if !ok || !v.Allows("chat", "read") || v.Allows("chat", "send") || v.Allows("other", "read") {
		t.Fatal(v)
	}
	b, _ := os.ReadFile(filepath.Join(st.Root, "control-grants.json"))
	if strings.Contains(string(b), token) {
		t.Fatal("plaintext token persisted")
	}
	r.Revoke(v.ID)
	if _, ok = r.Authenticate(token); ok {
		t.Fatal("revoked grant accepted")
	}
}
