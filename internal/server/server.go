// Package server exposes an authenticated, loopback-only control plane. Browser
// pages never receive the admin token. Scoped MCP credentials cannot approve
// their own operations, edit configuration, start processes or proxy SSH hosts.
package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"axenra.local/app/internal/approval"
	"axenra.local/app/internal/atp"
	"axenra.local/app/internal/browser"
	"axenra.local/app/internal/chat"
	"axenra.local/app/internal/control"
	"axenra.local/app/internal/desktopview"
	gh "axenra.local/app/internal/github"
	"axenra.local/app/internal/gitops"
	"axenra.local/app/internal/identity"
	"axenra.local/app/internal/jobs"
	"axenra.local/app/internal/mcp"
	"axenra.local/app/internal/project"
	"axenra.local/app/internal/ssh"
	"axenra.local/app/internal/store"
	"axenra.local/app/internal/taskboard"
	"axenra.local/app/internal/transfer"
	"axenra.local/app/internal/tunnel"
	"axenra.local/app/internal/vault"
	"axenra.local/app/internal/workflow"
)

const Version = identity.Version

//go:embed web/*
var webFiles embed.FS

type Options struct {
	ChatDriver                 chat.Driver
	Data, Browser, Chromium    string
	ChromiumProxy              string
	Headless, NoSandboxForTest bool
	Transport                  browser.Transport
	Shutdown                   func()
	ArtifactsDir               string
}
type scope struct {
	ChatID          string            `json:"chatId,omitempty"`
	BindingDigest   string            `json:"bindingDigest,omitempty"`
	SessionDigests  map[string]string `json:"sessionDigests,omitempty"`
	AllowedSessions []string          `json:"allowedSessions,omitempty"`
	ID              string            `json:"id"`
	Hash            string            `json:"hash"`
	Session         string            `json:"session"`
	Label           string            `json:"label"`
	Created         time.Time         `json:"created"`
}
type credential struct {
	Trigger       *control.Grant
	Admin         bool
	Session, Hash string
}
type mcpSession struct {
	Hash, Session string
	Used          time.Time
}
type remoteTool struct {
	client mcp.Client
	name   string
	tool   approval.Tool
}
type Server struct {
	Desktop          *desktopview.Manager
	desktopMu        sync.Mutex
	mcpSurface       string
	Tasks            *taskboard.Manager
	Tunnel           *tunnel.Manager
	Chat             *chat.Manager
	Jobs             *jobs.Manager
	Grants           *control.Registry
	InstanceID       string
	profileMu        sync.Mutex
	uiMu             sync.Mutex
	uiTickets        map[string]time.Time
	uiSessions       map[string]time.Time
	ATP              *atp.Scheduler
	Git              *gitops.Manager
	GitHub           *gh.Manager
	Projects         *project.Repository
	Store            *store.Store
	Engine           *browser.Engine
	Bridge           *browser.Bridge
	Approvals        *approval.Manager
	SSH              *ssh.Manager
	Config           *configStore
	Token            string
	Vault            *vault.Vault
	Transfers        *transfer.Manager
	Computer         *computerState
	Mode             string
	mu               sync.Mutex
	sessionLifecycle sync.RWMutex
	scopes           map[string]scope
	mcpSessions      map[string]mcpSession
	ext              map[string]remoteTool
	clients          []mcp.Client
	recordings       map[string]*recording
	routines         *workflow.Runner
	ctx              context.Context
	cancel           context.CancelFunc
	web              http.Handler
	slots            chan struct{}
	streams          chan struct{}
	once             sync.Once
	mcpRefresh       sync.Mutex
	shutdown         func()
	artifactsDir     string
}

func New(opts Options) (*Server, error) {
	if opts.Data == "" {
		return nil, errors.New("explicit data directory required")
	}
	st, err := store.Open(opts.Data)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Server, error) { st.Close(); return nil, err }
	cfg, err := loadConfig(st)
	if err != nil {
		return fail(err)
	}
	projects, err := project.New(st)
	if err != nil {
		return fail(err)
	}
	tokenPath := filepath.Join(st.Root, "auth.token")
	tokenBytes, err := os.ReadFile(tokenPath)
	if os.IsNotExist(err) {
		tokenBytes = []byte(secret())
		err = store.Atomic(tokenPath, tokenBytes, 0600)
	}
	if err != nil {
		return fail(err)
	}
	token := strings.TrimSpace(string(tokenBytes))
	if len(token) < 32 {
		return fail(errors.New("invalid auth.token; refuses weak credentials"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{Projects: projects, Store: st, Config: cfg, Token: token, Mode: opts.Browser, ctx: ctx, cancel: cancel, scopes: map[string]scope{}, mcpSessions: map[string]mcpSession{}, ext: map[string]remoteTool{}, recordings: map[string]*recording{}, slots: make(chan struct{}, 64), streams: make(chan struct{}, 8)}
	s.shutdown = opts.Shutdown
	s.artifactsDir = opts.ArtifactsDir
	s.Transfers, err = transfer.New(st)
	if err != nil {
		cancel()
		return fail(err)
	}
	s.Vault = vault.Open(st.Root)
	if key := identity.Env("AXENRA_VAULT_KEY"); key != "" {
		if err := s.Vault.Unlock(key); err != nil {
			cancel()
			return fail(err)
		}
	}
	var trans browser.Transport = opts.Transport
	if trans == nil {
		switch opts.Browser {
		case "managed", "":
			s.Mode = "managed"
			trans = browser.NewManaged(browser.ManagedOptions{Executable: opts.Chromium, Proxy: opts.ChromiumProxy, Root: st.Root, Headless: opts.Headless, NoSandboxForTest: opts.NoSandboxForTest})
		default:
			cancel()
			return fail(errors.New("browser must be managed Chromium"))
		}
	}
	s.Engine = browser.NewEngine(trans, st.Root)
	s.Engine.Events = func(sid, kind string, data any) { _, _ = st.Append(sid, kind, data) }
	s.Approvals = approval.NewManager(st)
	s.ATP, err = atp.New(st)
	if err != nil {
		s.Approvals.Close()
		s.Engine.Transport.Close()
		cancel()
		return fail(err)
	}
	home, _ := os.UserHomeDir()
	s.Git = &gitops.Manager{Home: home}
	s.GitHub = gh.New(st)
	if err = s.initComputer(); err != nil {
		s.Close()
		return nil, err
	}
	s.SSH = ssh.NewManager()
	s.SSH.ResolveSecret = s.Vault.Get
	s.routines = workflow.New(st, filepath.Join(st.Root, "routines"))
	_ = os.MkdirAll(s.routines.Root, 0700)
	s.routines.Execute = func(ctx context.Context, sid, name string, args map[string]any) (any, error) {
		actor, _ := ctx.Value(actorKey{}).(string)
		if actor == "" {
			actor = "agent"
		}
		if actor == "agent" && !s.readOnly(name) {
			if err := s.Approvals.Ask(ctx, "routine", sid, name, args); err != nil {
				return nil, err
			}
		}
		return s.doTool(ctx, sid, actor, name, args, 1)
	}
	s.routines.Notify = func(sid, msg string) { _, _ = s.Store.Append(sid, "routine.human", map[string]any{"message": msg}) }
	s.routines.CloseBrowser = trans.CloseSession
	var saved []scope
	if err = st.Read("token-scopes", &saved); err != nil && !os.IsNotExist(err) {
		s.Close()
		return nil, err
	}
	for _, x := range saved {
		s.scopes[x.Hash] = x
	}
	if err = s.initUnified(opts); err != nil {
		s.Close()
		return nil, err
	}
	s.uiTickets = map[string]time.Time{}
	s.uiSessions = map[string]time.Time{}
	if err = s.initDesktops(); err != nil {
		s.Close()
		return nil, err
	}
	if err = s.initExposure(); err != nil {
		s.Close()
		return nil, err
	}
	if err = s.initTasks(); err != nil {
		s.Close()
		return nil, err
	}
	static, _ := fs.Sub(webFiles, "web")
	s.web = http.FileServer(http.FS(static))
	return s, nil
}

type actorKey struct{}

func secret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func digest(token string) string { h := sha256.Sum256([]byte(token)); return hex.EncodeToString(h[:]) }
func (s *Server) Close() {
	s.once.Do(func() {
		s.cancel()
		if s.Desktop != nil {
			s.Desktop.Close()
		}
		if s.Tunnel != nil {
			s.Tunnel.Close()
		}
		if s.Chat != nil {
			s.Chat.Close()
		}
		if s.Jobs != nil {
			s.Jobs.Close()
		}
		if s.ATP != nil {
			s.ATP.Close()
		}
		if s.Computer != nil {
			s.Computer.Helper.Close()
		}
		if s.Approvals != nil {
			s.Approvals.Close()
		}
		s.mu.Lock()
		recs := []*recording{}
		for _, r := range s.recordings {
			recs = append(recs, r)
		}
		clients := append([]mcp.Client(nil), s.clients...)
		s.mu.Unlock()
		for _, r := range recs {
			r.cancel()
			<-r.done
		}
		for _, c := range clients {
			_ = c.Close()
		}
		if s.SSH != nil {
			s.SSH.Close()
		}
		if s.Engine != nil {
			_ = s.Engine.Transport.Close()
		}
		if s.Vault != nil {
			s.Vault.Lock()
		}
		_ = s.Store.Close()
	})
}
func (s *Server) authenticate(r *http.Request) (credential, bool) {
	if session, err := r.Cookie("axenra_session"); err == nil {
		s.uiMu.Lock()
		expiry, ok := s.uiSessions[digest(session.Value)]
		s.uiMu.Unlock()
		if ok && time.Now().Before(expiry) {
			return credential{Admin: true, Hash: "ui"}, true
		}
	}
	a := r.Header.Get("Authorization")
	if !strings.HasPrefix(a, "Bearer ") {
		return credential{}, false
	}
	token := strings.TrimPrefix(a, "Bearer ")
	if len(token) > 256 {
		return credential{}, false
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(s.Token)) == 1 {
		return credential{Admin: true, Hash: digest(token)}, true
	}
	if s.Grants != nil {
		if grant, ok := s.Grants.Authenticate(token); ok {
			return credential{Trigger: &grant, Hash: digest(token)}, true
		}
	}
	hash := digest(token)
	s.mu.Lock()
	sc, ok := s.scopes[hash]
	s.mu.Unlock()
	return credential{Session: sc.Session, Hash: hash}, ok
}
func allowedConfiguredHost(raw string) bool {
	allowed := strings.TrimSpace(os.Getenv("AXENRA_ALLOWED_HOSTS"))
	if allowed == "" {
		return false
	}
	host, _, err := net.SplitHostPort(raw)
	if err != nil {
		host = raw
	}
	host = strings.Trim(host, "[]")
	for _, entry := range strings.Split(allowed, ",") {
		if candidate := strings.TrimSpace(entry); candidate != "" && strings.EqualFold(host, candidate) {
			return true
		}
	}
	return false
}
func loopbackHost(raw string) bool {
	host, _, err := net.SplitHostPort(raw)
	if err != nil {
		host = raw
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" || allowedConfiguredHost(host) {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
func jsonOut(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func failHTTP(w http.ResponseWriter, status int, err error) {
	jsonOut(w, status, map[string]any{"error": err.Error()})
}
func decode(r *http.Request, out any) error {
	d := json.NewDecoder(io.LimitReader(r.Body, (16<<20)+1))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return errors.New("exactly one JSON object required")
	}
	return nil
}
func method(r *http.Request, v string) error {
	if r.Method != v {
		return errors.New("method must be " + v)
	}
	return nil
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	identity.SetHeader(w.Header(), "Instance", s.InstanceID)
	if expected, pinErr := identity.Header(r.Header, "Expected-Instance"); pinErr != nil || (expected != "" && expected != s.InstanceID) {
		failHTTP(w, 409, errors.New("controller identity mismatch"))
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'self' ws: wss:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	if !loopbackHost(r.Host) {
		failHTTP(w, 403, errors.New("loopback Host required"))
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, e := url.Parse(origin)
		if e != nil || u.Path != "" {
			failHTTP(w, 403, errors.New("cross-origin requests refused"))
			return
		}
		hostMatch := u.Host == r.Host || (allowedConfiguredHost(u.Host) && (r.Host == u.Host || loopbackHost(r.Host)))
		if !hostMatch || (u.Scheme != "http" && u.Scheme != "https") {
			failHTTP(w, 403, errors.New("cross-origin requests refused"))
			return
		}
	}
	if strings.HasPrefix(r.URL.Path, "/mcp/") {
		s.PublicMCP(w, r)
		return
	}
	if r.URL.Path == "/v1/ui/login" {
		s.uiLogin(w, r)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/v1/") {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(405)
			return
		}
		s.web.ServeHTTP(w, r)
		return
	}
	cred, ok := s.authenticate(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", "Bearer")
		failHTTP(w, 401, errors.New("authentication required"))
		return
	}
	if !cred.Admin && cred.Trigger == nil && r.URL.Path != "/v1/mcp" {
		failHTTP(w, 403, errors.New("scoped tool credential cannot access the control plane"))
		return
	}
	if cred.Trigger != nil && !isUnifiedPath(r.URL.Path) {
		failHTTP(w, 403, errors.New("trigger cannot access administration or tools"))
		return
	}
	if r.URL.Path == "/v1/machines/stream" {
		if !cred.Admin {
			failHTTP(w, 403, errForbidden)
			return
		}
		s.desktopStream(w, r)
		return
	}
	if r.URL.Path == "/v1/events/stream" {
		select {
		case s.streams <- struct{}{}:
			defer func() { <-s.streams }()
		default:
			failHTTP(w, 429, errors.New("event stream budget exceeded"))
			return
		}
		s.stream(w, r)
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		failHTTP(w, 429, errors.New("concurrent request budget exceeded"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)

	// Serialize deletion with all finite session operations; streams have already
	// been dispatched above and are read-only.
	if (r.URL.Path == "/v1/sessions" && r.Method != "GET") || (r.URL.Path == "/v1/config" && r.Method == "PUT") {
		s.sessionLifecycle.Lock()
		defer s.sessionLifecycle.Unlock()
	} else {
		s.sessionLifecycle.RLock()
		defer s.sessionLifecycle.RUnlock()
	}
	expected, pinErr := identity.Header(r.Header, "Expected-Workspace")
	targetSession, sidErr := identity.Header(r.Header, "Workspace-Session")
	if pinErr != nil || sidErr != nil {
		failHTTP(w, 409, errors.New("conflicting workspace identity headers"))
		return
	}
	if expected != "" {
		ss, ok := s.Config.Session(targetSession)
		if !ok || sessionDigest(ss) != expected {
			failHTTP(w, 409, errors.New("remote workspace binding changed; no operation executed"))
			return
		}
	}

	if r.URL.Path == "/v1/mcp" {
		s.handleMCP(w, r, cred)
		return
	}
	if isUnifiedPath(r.URL.Path) {
		s.unified(w, r, cred)
		return
	}
	if r.URL.Path == "/v1/ui-ticket" {
		s.uiTicket(w, r)
		return
	}
	if yes, v, e := s.forwardWorkspaceRoute(r); yes {
		if e != nil {
			failHTTP(w, 400, e)
		} else {
			jsonOut(w, 200, v)
		}
		return
	}
	if r.URL.Path == "/v1/tasks" || strings.HasPrefix(r.URL.Path, "/v1/tasks/") {
		v, e := s.taskRequest(r)
		if e != nil {
			code := 400
			if errors.Is(e, taskboard.ErrConflict) {
				code = 409
			}
			if errors.Is(e, taskboard.ErrNotFound) {
				code = 404
			}
			failHTTP(w, code, e)
		} else {
			jsonOut(w, 200, v)
		}
		return
	}
	if r.URL.Path == "/v1/machines" || strings.HasPrefix(r.URL.Path, "/v1/machines/") {
		v, e := s.machineRequest(r)
		if e != nil {
			failHTTP(w, 400, e)
		} else {
			jsonOut(w, 200, v)
		}
		return
	}
	var value any
	var err error
	switch r.URL.Path {
	case "/v1/browser/frame", "/v1/browser/frame-input":
		value, err = s.frameRequest(r)
	case "/v1/mcp-surface":
		value, err = s.exposureRequest(r)
	case "/v1/projects/github":
		value, err = s.githubRequest(r)
	case "/v1/atp/runs", "/v1/atp/start", "/v1/atp/stop", "/v1/atp/held", "/v1/projects/atp", "/v1/git":
		value, err = s.projectRuntime(r)
	case "/v1/runtime", "/v1/runtime/send", "/v1/runtime/ui", "/v1/runtime/stop", "/v1/runtime/events":
		err = errors.New("inference runtimes removed: use ordinary ChatGPT through /v1/chats")
	case "/v1/projects/board", "/v1/projects/laments":
		value, err = s.projectRequest(r)
	case "/v1/computer/settings", "/v1/computer/capabilities", "/v1/computer/native":
		value, err = s.computerRequest(r)
	case "/v1/transfers", "/v1/transfers/status", "/v1/transfers/chunk", "/v1/transfers/commit", "/v1/transfers/abort", "/v1/transfers/download":
		value, err = s.transferRequest(r)
	case "/v1/daemon/stop":
		err = method(r, "POST")
		if err == nil {
			if s.shutdown == nil {
				err = errors.New("daemon shutdown callback unavailable")
			} else {
				value = map[string]bool{"stopping": true}
				go func() { time.Sleep(100 * time.Millisecond); s.shutdown() }()
			}
		}
	case "/v1/vault/status":
		err = method(r, "GET")
		value = map[string]any{"unlocked": s.Vault.Unlocked(), "externalKeyRequired": true, "contains": "credentials only; profiles and conversations are not encrypted"}
	case "/v1/vault/unlock":
		var p struct {
			Key string `json:"key"`
		}
		if err = method(r, "POST"); err == nil {
			err = decode(r, &p)
		}
		if err == nil {
			err = s.Vault.Unlock(p.Key)
			value = map[string]bool{"unlocked": err == nil}
		}
	case "/v1/vault/lock":
		if err = method(r, "POST"); err == nil {
			s.Vault.Lock()
			value = map[string]bool{"locked": true}
		}
	case "/v1/credentials":
		if r.Method == "GET" {
			value, err = s.Vault.List()
		} else if r.Method == "PUT" {
			var p struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			}
			if err = decode(r, &p); err == nil {
				err = s.Vault.Put(p.Name, p.Value)
				value = map[string]bool{"stored": err == nil}
			}
		} else if r.Method == "DELETE" {
			err = s.Vault.Delete(r.URL.Query().Get("name"))
			value = map[string]bool{"deleted": err == nil}
		} else {
			err = errors.New("GET, PUT or DELETE required")
		}
	case "/v1/events/cursor":
		err = method(r, "GET")
		value = s.Store.Range()
	case "/v1/health":
		err = method(r, "GET")
		value = map[string]any{"instanceId": s.InstanceID, "ok": true, "protocol": 1, "version": Version, "browser": s.Mode, "productionQualified": false, "features": map[string]bool{"tools": true, "ordinaryChatGPT": true, "inferenceAPIs": false, "mcpClient": true, "mcpServer": true, "ssh": true, "cef": false, "browserTasks": true, "frameCapabilities": true, "dedicatedDesktopViewer": true, "agentDesktopInput": false, "compactMCP": true}}
	case "/v1/config":
		if r.Method == "GET" {
			value = s.Config.Get()
		} else if r.Method == "PUT" {
			var c Config
			if err = decode(r, &c); err == nil {
				for _, ss := range c.Sessions {
					if err = s.checkSessionChange(ss); err != nil {
						break
					}
				}
				if err == nil {
					for _, b := range s.Chat.List() {
						for _, sid := range b.Sessions() {
							found := false
							for _, ss := range c.Sessions {
								if ss.ID == sid {
									found = true
									break
								}
							}
							if !found {
								err = errors.New("cannot remove any chat-bound workspace through configuration replacement")
								break
							}
						}
						if err != nil {
							break
						}
					}
				}
				if err == nil {
					err = s.checkConfigurationRemoval(c)
					if err == nil {
						err = s.Config.Set(c)
					}
				}
				value = c
			}
		} else {
			err = errors.New("GET or PUT required")
		}
	case "/v1/sessions":
		if r.Method == "GET" {
			value = s.Config.Get().Sessions
		} else if r.Method == "POST" {
			var session Session
			if err = decode(r, &session); err == nil {
				err = s.checkSessionChange(session)
				if err == nil && session.HostID != "" {
					err = s.enrollRemote(r.Context(), &session)
				}
				if err == nil {
					err = s.Config.Upsert(session)
				}
				value = session
			}
		} else if r.Method == "DELETE" {
			err = s.deleteSession(r.URL.Query().Get("session"))
			value = map[string]bool{"deleted": err == nil}
		} else {
			err = errors.New("GET, POST or DELETE required")
		}

	case "/v1/control":
		if r.Method == "GET" {
			value, err = s.Engine.Control(r.URL.Query().Get("session"), "")
		} else if r.Method == "POST" {
			var p struct {
				Session string `json:"session"`
				Owner   string `json:"owner"`
			}
			if err = decode(r, &p); err == nil {
				value, err = s.controlWorkspace(p.Session, p.Owner)
			}
		} else {
			err = errors.New("GET or POST required")
		}
	case "/v1/tools":
		err = method(r, "GET")
		value = s.Tools()
	case "/v1/tools/call":
		var p toolRequest
		if err = method(r, "POST"); err == nil {
			err = decode(r, &p)
		}
		if err == nil {
			c, e := s.Engine.Control(p.Session, "")
			err = e
			readOnly := s.readOnly(browser.Canonical(p.Name))
			if err == nil && !readOnly && c.Owner != "human" {
				if s.Approvals.Busy(p.Session) {
					err = errors.New("take human control before sending manual actions")
				} else {
					_, err = s.Engine.Control(p.Session, "human")
				}
			}
			if err == nil {
				value, err = s.doTool(r.Context(), p.Session, "human", p.Name, p.Arguments, 0)
			}
		}
	case "/v1/browser/tabs":
		err = method(r, "GET")
		sid := r.URL.Query().Get("session")
		if _, ok := s.Config.Session(sid); !ok {
			err = errors.New("unknown session")
		}
		if err == nil {
			value, err = s.Engine.Observe(r.Context(), sid, "tabs", nil)
		}
	case "/v1/browser/viewport":
		var p struct {
			Session string `json:"session"`
			browser.ViewportSettings
		}
		if err = method(r, "POST"); err == nil {
			err = decode(r, &p)
		}
		if err == nil {
			if _, ok := s.Config.Session(p.Session); !ok {
				err = errors.New("unknown session")
			} else {
				value, err = s.Engine.ConfigureViewport(r.Context(), p.Session, p.ViewportSettings)
			}
		}
	case "/v1/view":
		err = method(r, "GET")
		sid := r.URL.Query().Get("session")
		if _, ok := s.Config.Session(sid); !ok {
			err = errors.New("unknown session")
		}
		if err == nil {
			a := map[string]any{}
			if tab := r.URL.Query().Get("tab"); tab != "" {
				a["tab"] = tab
			}
			value, err = s.Engine.Observe(r.Context(), sid, "screenshot", a)
		}
	case "/v1/input":
		var p struct {
			Session   string         `json:"session"`
			Arguments map[string]any `json:"arguments"`
		}
		if err = method(r, "POST"); err == nil {
			err = decode(r, &p)
		}
		if err == nil {
			_ = s.Approvals.Stop(p.Session)
			_, _ = s.Engine.Control(p.Session, "human")
			value, err = s.Engine.Run(r.Context(), p.Session, "human", "input", p.Arguments)
		}
	case "/v1/runs", "/v1/runs/stop":
		err = errors.New("provider runs removed: use /v1/inputs and /v1/chats/stop")

	case "/v1/approvals":
		if r.Method == "GET" {
			value = s.Approvals.Approvals()
		} else if r.Method == "POST" {
			var p struct {
				ID       string `json:"id"`
				Approved bool   `json:"approved"`
			}
			if err = decode(r, &p); err == nil {
				err = s.Approvals.Approve(p.ID, p.Approved)
				value = map[string]bool{"recorded": err == nil}
			}
		} else {
			err = errors.New("GET or POST required")
		}
	case "/v1/events":
		err = method(r, "GET")
		after, _ := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
		cursor := s.Store.Range()
		identity.SetHeader(w.Header(), "Events-First", strconv.FormatUint(cursor.First, 10))
		if after > 0 && cursor.First > 0 && after < cursor.First-1 {
			identity.SetHeader(w.Header(), "Events-Gap", "true")
		}
		value = s.Store.Events(after, r.URL.Query().Get("session"), 1000)
	case "/v1/artifacts":
		err = method(r, "GET")
		if err == nil {
			value, err = browser.ListArtifacts(s.Store.Root, r.URL.Query().Get("session"))
		}
	case "/v1/artifact":
		if err = method(r, "GET"); err == nil {
			var a browser.Artifact
			a, err = browser.VerifyArtifact(s.Store.Root, r.URL.Query().Get("session"), r.URL.Query().Get("id"))
			if err == nil {
				f, e := os.Open(a.Path)
				if e != nil {
					err = e
				} else {
					defer f.Close()
					w.Header().Set("Content-Type", "application/octet-stream")
					w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", a.Name))
					http.ServeContent(w, r, a.Name, a.Created, f)
					return
				}
			}
		}
	case "/v1/tokens":
		value, err = s.tokens(r)
	case "/v1/mcp/refresh":
		err = method(r, "POST")
		if err == nil {
			value, err = s.refreshMCP(r.Context())
		}
	case "/v1/hosts/bootstrap":
		var p struct {
			ID      string               `json:"id"`
			Options ssh.BootstrapOptions `json:"options"`
		}
		if err = method(r, "POST"); err == nil {
			err = decode(r, &p)
		}
		if err == nil {
			value, err = s.bootstrapHost(r.Context(), p.ID, p.Options)
		}
	case "/v1/hosts/detect":
		var p struct {
			ID string `json:"id"`
		}
		if err = method(r, "POST"); err == nil {
			err = decode(r, &p)
		}
		if err == nil {
			h, ok := s.Config.Host(p.ID)
			if !ok {
				err = errors.New("unknown host")
			} else {
				value, err = s.SSH.Detect(r.Context(), h)
			}
		}
	case "/v1/hosts/status":
		err = method(r, "GET")
		value = s.SSH.Status()
	case "/v1/hosts/resolve":
		err = errors.New("use reviewed /v1/ssh/import and /v1/ssh/resolve; unreviewed ssh -G can execute Match exec")
	case "/v1/hosts/connect", "/v1/hosts/disconnect":
		var p struct {
			ID string `json:"id"`
		}
		if err = method(r, "POST"); err == nil {
			err = decode(r, &p)
		}
		if err == nil {
			if strings.HasSuffix(r.URL.Path, "disconnect") {
				err = s.SSH.Disconnect(p.ID)
				value = map[string]bool{"disconnected": err == nil}
			} else {
				found := false
				for _, h := range s.Config.Get().Hosts {
					if h.ID == p.ID {
						found = true
						value, err = s.SSH.Connect(r.Context(), h)
						break
					}
				}
				if !found {
					err = errors.New("unknown host")
				}
			}
		}
	case "/v1/remote-artifact":
		err = method(r, "GET")
		if err == nil {
			q := r.URL.Query()
			sid, id := q.Get("session"), q.Get("id")
			if !store.ValidID(sid) || !store.ValidID(id) {
				err = errors.New("invalid artifact identity")
			} else {
				var rr *http.Response
				rr, err = s.SSH.Do(r.Context(), q.Get("host"), "GET", "/v1/artifact?session="+url.QueryEscape(sid)+"&id="+url.QueryEscape(id), nil)
				if err == nil {
					defer rr.Body.Close()
					w.Header().Set("Content-Type", "application/octet-stream")
					w.Header().Set("Content-Disposition", "attachment")
					w.WriteHeader(rr.StatusCode)
					_, _ = io.Copy(w, io.LimitReader(rr.Body, 64<<20))
					return
				}
			}
		}
	case "/v1/remote":
		var p struct {
			Host   string          `json:"host"`
			Method string          `json:"method"`
			Path   string          `json:"path"`
			Body   json.RawMessage `json:"body"`
		}
		if err = method(r, "POST"); err == nil {
			err = decode(r, &p)
		}
		if err == nil {
			if strings.HasPrefix(p.Path, "/v1/remote") || strings.HasPrefix(p.Path, "/v1/bridge/") || strings.HasPrefix(p.Path, "/v1/computer/native") || strings.HasPrefix(p.Path, "/v1/events/stream") {
				err = errors.New("recursive proxy and remote UI bridges refused")
			} else {
				var rr *http.Response
				rr, err = s.SSH.Do(r.Context(), p.Host, p.Method, p.Path, strings.NewReader(string(p.Body)))
				if err == nil {
					defer rr.Body.Close()
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(rr.StatusCode)
					_, _ = io.Copy(w, io.LimitReader(rr.Body, 32<<20))
					return
				}
			}
		}
	case "/v1/bridge/poll", "/v1/bridge/authorize", "/v1/bridge/result", "/v1/bridge/event", "/v1/extensions/browser":
		err = errors.New("legacy Electron bridge retired; use Go browser/session endpoints")

	default:
		failHTTP(w, 404, errors.New("endpoint not found"))
		return
	}
	if err != nil {
		failHTTP(w, 400, err)
		return
	}
	if value == nil {
		value = map[string]bool{"ok": true}
	}
	jsonOut(w, 200, value)
}
func (s *Server) tokens(r *http.Request) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	persist := func() error {
		list := []scope{}
		for _, x := range s.scopes {
			list = append(list, x)
		}
		return s.Store.Write("token-scopes", list)
	}
	switch r.Method {
	case "GET":
		list := []scope{}
		for _, x := range s.scopes {
			x.Hash = ""
			list = append(list, x)
		}
		return list, nil
	case "DELETE":
		id := r.URL.Query().Get("id")
		for h, x := range s.scopes {
			if x.ID == id {
				delete(s.scopes, h)
				return map[string]bool{"revoked": true}, persist()
			}
		}
		return nil, errors.New("token id not found")
	case "POST":
		var p struct {
			Session string `json:"session"`
			Label   string `json:"label"`
		}
		if err := decode(r, &p); err != nil {
			return nil, err
		}
		if _, ok := s.Config.Session(p.Session); !ok {
			return nil, errors.New("unknown session")
		}
		if len(s.scopes) >= 1000 {
			return nil, errors.New("credential limit")
		}
		token := secret()
		x := scope{ID: store.ID(), Hash: digest(token), Session: p.Session, Label: p.Label, Created: time.Now().UTC()}
		s.scopes[x.Hash] = x
		if err := persist(); err != nil {
			delete(s.scopes, x.Hash)
			return nil, err
		}
		return map[string]any{"id": x.ID, "session": x.Session, "token": token, "scope": "mcp-tools-only"}, nil
	}
	return nil, errors.New("GET, POST or DELETE required")
}
