// Package tunnel owns an optional locally managed cloudflared process. It only
// generates an ingress for the tools-only listener, never for the control UI.
package tunnel

import (
	"axenra.local/app/internal/processenv"
	"axenra.local/app/internal/store"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Config struct {
	Executable      string `json:"executable"`
	CredentialsFile string `json:"credentialsFile"`
	Hostname        string `json:"hostname"`
	AutoStart       bool   `json:"autoStart"`
	Digest          string `json:"digest,omitempty"`
}
type Preview struct {
	Config   Config `json:"config"`
	TunnelID string `json:"tunnelId"`
	Origin   string `json:"origin"`
	YAML     string `json:"generatedConfig"`
	Digest   string `json:"digest"`
	Warning  string `json:"warning"`
}
type Status struct {
	Config       Config    `json:"config"`
	State        string    `json:"state"`
	PID          int       `json:"pid,omitempty"`
	Since        time.Time `json:"since,omitempty"`
	Error        string    `json:"error,omitempty"`
	Log          string    `json:"log,omitempty"`
	PublicOrigin string    `json:"publicOrigin,omitempty"`
	Reachability string    `json:"reachability"`
}
type Manager struct {
	mu       sync.Mutex
	st       *store.Store
	endpoint string
	cfg      Config
	state    Status
	cancel   context.CancelFunc
	done     chan struct{}
	closed   bool
}

var hostname = regexp.MustCompile(`^(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,63}$`)
var uuid = regexp.MustCompile(`^[a-fA-F0-9]{8}-(?:[a-fA-F0-9]{4}-){3}[a-fA-F0-9]{12}$`)

func New(st *store.Store) (*Manager, error) {
	m := &Manager{st: st}
	if e := st.Read("tunnel-config", &m.cfg); e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	m.state = Status{Config: m.cfg, State: "stopped", Reachability: "not_verified"}
	return m, nil
}
func (m *Manager) SetEndpoint(endpoint string) error {
	u, e := url.Parse(endpoint)
	if e != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" {
		return errors.New("tools-only explicit loopback endpoint required")
	}
	m.mu.Lock()
	m.endpoint = endpoint
	auto := m.cfg.AutoStart
	m.mu.Unlock()
	if auto {
		return m.Start()
	}
	return nil
}
func boundedFile(path string, limit int64) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("absolute reviewed file path required")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return nil, errors.New("file type or size refused")
	}
	return io.ReadAll(io.LimitReader(f, limit+1))
}
func (m *Manager) preview(c Config) (Preview, []byte, error) {
	p := Preview{Config: c, Origin: m.endpoint, Warning: "Uses your existing locally managed tunnel and DNS route. Applies a private credentials copy and a tools-only ingress. No account or DNS mutation is performed. Running is not proof of public reachability."}
	if m.endpoint == "" {
		return p, nil, errors.New("MCP listener has not been configured by the launcher")
	}
	if !hostname.MatchString(c.Hostname) || len(c.Hostname) > 253 {
		return p, nil, errors.New("exact public DNS hostname required")
	}
	exe, e := boundedFile(c.Executable, 256<<20)
	if e != nil {
		return p, nil, e
	}
	secret, e := boundedFile(c.CredentialsFile, 1<<20)
	if e != nil {
		return p, nil, e
	}
	var cred struct {
		AccountTag   string `json:"AccountTag"`
		TunnelSecret string `json:"TunnelSecret"`
		TunnelID     string `json:"TunnelID"`
	}
	d := json.NewDecoder(strings.NewReader(string(secret)))
	d.DisallowUnknownFields()
	if e = d.Decode(&cred); e != nil {
		return p, nil, e
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return p, nil, errors.New("one credentials object required")
	}
	if !uuid.MatchString(cred.TunnelID) || cred.AccountTag == "" || len(cred.TunnelSecret) < 20 {
		return p, nil, errors.New("locally managed tunnel credentials required")
	}
	p.TunnelID = cred.TunnelID
	quote := func(v string) string { b, _ := json.Marshal(v); return string(b) }
	p.YAML = "tunnel: " + quote(cred.TunnelID) + "\ncredentials-file: " + quote(filepath.Join(m.st.Root, "tunnel", "credentials.json")) + "\nno-autoupdate: true\ningress:\n  - hostname: " + quote(c.Hostname) + "\n    service: " + quote(m.endpoint) + "\n  - service: http_status:404\n"
	c.Digest = ""
	raw, _ := json.Marshal(c)
	h := sha256.New()
	h.Write(raw)
	h.Write(exe)
	h.Write(secret)
	h.Write([]byte(p.YAML))
	p.Digest = hex.EncodeToString(h.Sum(nil))
	return p, secret, nil
}
func (m *Manager) Preview(c Config) (Preview, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, _, e := m.preview(c)
	return p, e
}
func (m *Manager) Apply(c Config, digest string) (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		return m.state, errors.New("stop the current tunnel before changing configuration")
	}
	p, secret, e := m.preview(c)
	if e != nil {
		return m.state, e
	}
	if digest == "" || digest != p.Digest {
		return m.state, errors.New("tunnel inputs changed since preview")
	}
	if e = store.Atomic(filepath.Join(m.st.Root, "tunnel", "credentials.json"), secret, 0600); e != nil {
		return m.state, e
	}
	if e = store.Atomic(filepath.Join(m.st.Root, "tunnel", "config.yml"), []byte(p.YAML), 0600); e != nil {
		return m.state, e
	}
	c.Digest = digest
	if e = m.st.Write("tunnel-config", c); e != nil {
		return m.state, e
	}
	m.cfg = c
	m.state = Status{Config: c, State: "configured", PublicOrigin: "https://" + c.Hostname, Reachability: "not_verified"}
	return m.state, nil
}
func (m *Manager) Start() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("tunnel manager closed")
	}
	if m.cancel != nil {
		return nil
	}
	p, secret, e := m.preview(m.cfg)
	if e != nil {
		return e
	}
	if p.Digest != m.cfg.Digest {
		return errors.New("tunnel executable, credentials or MCP endpoint changed; review again")
	}
	if e = store.Atomic(filepath.Join(m.st.Root, "tunnel", "credentials.json"), secret, 0600); e != nil {
		return e
	}
	if e = store.Atomic(filepath.Join(m.st.Root, "tunnel", "config.yml"), []byte(p.YAML), 0600); e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, m.cfg.Executable, "tunnel", "--config", filepath.Join(m.st.Root, "tunnel", "config.yml"), "--no-autoupdate", "run", p.TunnelID)
	cmd.Env = processenv.Safe()
	cmd.WaitDelay = 2 * time.Second
	log := &tail{limit: 8192}
	cmd.Stdout = log
	cmd.Stderr = log
	if e = cmd.Start(); e != nil {
		cancel()
		m.state.Error = e.Error()
		m.state.State = "error"
		return e
	}
	m.cancel = cancel
	m.done = make(chan struct{})
	done := m.done
	m.state = Status{Config: m.cfg, State: "running", PID: cmd.Process.Pid, Since: time.Now().UTC(), PublicOrigin: "https://" + m.cfg.Hostname, Reachability: "not_verified"}
	go func() {
		e := cmd.Wait()
		m.mu.Lock()
		defer m.mu.Unlock()
		m.cancel = nil
		m.state.PID = 0
		m.state.Log = log.String()
		if ctx.Err() != nil {
			m.state.State = "stopped"
		} else {
			m.state.State = "exited"
			if e != nil {
				m.state.Error = e.Error()
			}
		}
		close(done)
	}()
	return nil
}

// EnsureAuto recovers only an already-reviewed, explicitly auto-starting tunnel.
// It never configures an account, creates DNS records, or treats a child PID as
// evidence that ChatGPT can reach MCP. A trigger credential cannot alter inputs.
func (m *Manager) EnsureAuto() error {
	m.mu.Lock()
	auto, running := m.cfg.AutoStart, m.cancel != nil
	m.mu.Unlock()
	if !auto || running {
		return nil
	}
	return m.Start()
}

// Readiness omits private paths, credentials and child logs from trigger replies.
func (m *Manager) Readiness() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	listener := "not_started"
	if m.endpoint != "" {
		listener = "listening"
	}
	state := m.state.State
	if m.cfg.Digest == "" {
		state = "not_configured"
	}
	return map[string]string{"mcpListener": listener, "tunnel": state,
		"publicReachability": "not_verified", "chatgptConnector": "not_verified"}
}

func (m *Manager) Status() Status { m.mu.Lock(); defer m.mu.Unlock(); return m.state }
func (m *Manager) Stop() error {
	m.mu.Lock()
	c, done := m.cancel, m.done
	m.mu.Unlock()
	if c == nil {
		return nil
	}
	c()
	select {
	case <-done:
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("tunnel stop not confirmed")
	}
}
func (m *Manager) Close() { m.mu.Lock(); m.closed = true; m.mu.Unlock(); _ = m.Stop() }

type tail struct {
	mu    sync.Mutex
	b     []byte
	limit int
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(p)
	t.b = append(t.b, p...)
	if len(t.b) > t.limit {
		t.b = t.b[len(t.b)-t.limit:]
	}
	return n, nil
}
func (t *tail) String() string { t.mu.Lock(); defer t.mu.Unlock(); return fmt.Sprintf("%s", t.b) }
