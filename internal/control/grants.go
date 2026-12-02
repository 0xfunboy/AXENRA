// Package control owns revocable, attenuated credentials for local/SSH triggers.
package control

import (
	"axenra.local/app/internal/store"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"sort"
	"sync"
	"time"
)

type Grant struct {
	ID      string    `json:"id"`
	Label   string    `json:"label"`
	Hash    string    `json:"hash,omitempty"`
	Chats   []string  `json:"chats"`
	Actions []string  `json:"actions"`
	Expires time.Time `json:"expires"`
	Revoked bool      `json:"revoked"`
}
type Registry struct {
	mu     sync.Mutex
	st     *store.Store
	grants map[string]Grant
}

func Hash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func New(st *store.Store) (*Registry, error) {
	r := &Registry{st: st, grants: map[string]Grant{}}
	if e := st.Read("control-grants", &r.grants); e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	if r.grants == nil {
		r.grants = map[string]Grant{}
	}
	return r, nil
}
func (r *Registry) Mint(g Grant) (Grant, string, error) {
	g.Chats = append([]string(nil), g.Chats...)
	g.Actions = append([]string(nil), g.Actions...)
	if len(g.Chats) == 0 || len(g.Chats) > 100 || len(g.Label) > 160 {
		return g, "", errors.New("explicit chats and bounded label required")
	}
	for _, id := range g.Chats {
		if !store.ValidID(id) {
			return g, "", errors.New("invalid chat ID")
		}
	}
	for _, a := range g.Actions {
		switch a {
		case "read", "ensure", "send", "stop":
		default:
			return g, "", errors.New("unsupported trigger permission")
		}
	}
	if len(g.Actions) == 0 || g.Expires.Before(time.Now()) || g.Expires.After(time.Now().Add(366*24*time.Hour)) {
		return g, "", errors.New("permissions and expiry within one year required")
	}
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		return g, "", e
	}
	token := hex.EncodeToString(b)
	g.ID = store.ID()
	g.Hash = Hash(token)
	g.Revoked = false
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.grants) >= 1000 {
		return g, "", errors.New("grant budget exceeded")
	}
	r.grants[g.ID] = g
	if e := r.st.Write("control-grants", r.grants); e != nil {
		delete(r.grants, g.ID)
		return g, "", e
	}
	g.Hash = ""
	g.Chats = append([]string(nil), g.Chats...)
	g.Actions = append([]string(nil), g.Actions...)
	return g, token, nil
}
func (r *Registry) Authenticate(token string) (Grant, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	hash := Hash(token)
	for _, g := range r.grants {
		if g.Hash == hash && !g.Revoked && time.Now().Before(g.Expires) {
			g.Chats = append([]string(nil), g.Chats...)
			g.Actions = append([]string(nil), g.Actions...)
			return g, true
		}
	}
	return Grant{}, false
}
func (g Grant) Allows(id, action string) bool {
	chatOK, actionOK := false, false
	for _, v := range g.Chats {
		if v == id {
			chatOK = true
		}
	}
	for _, v := range g.Actions {
		if v == action {
			actionOK = true
		}
	}
	return chatOK && actionOK && !g.Revoked && time.Now().Before(g.Expires)
}
func (r *Registry) List() []Grant {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Grant{}
	for _, g := range r.grants {
		g.Hash = ""
		g.Chats = append([]string(nil), g.Chats...)
		g.Actions = append([]string(nil), g.Actions...)
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
func (r *Registry) Revoke(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	g, ok := r.grants[id]
	if !ok {
		return errors.New("unknown grant")
	}
	old := g
	g.Revoked = true
	r.grants[id] = g
	if e := r.st.Write("control-grants", r.grants); e != nil {
		r.grants[id] = old
		return e
	}
	return nil
}
