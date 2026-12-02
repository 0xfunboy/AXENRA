package cli

import (
	"axenra.local/app/internal/identity"
	"axenra.local/app/internal/processenv"
	"axenra.local/app/internal/service"
	"axenra.local/app/internal/store"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Profile struct {
	Name         string `json:"name"`
	Data         string `json:"data,omitempty"`
	URL          string `json:"url,omitempty"`
	TokenFile    string `json:"tokenFile,omitempty"`
	ControllerID string `json:"controllerId,omitempty"`
	SSH          string `json:"ssh,omitempty"`
	SSHConfig    string `json:"sshConfig,omitempty"`
	RemoteCLI    string `json:"remoteCli,omitempty"`
	RemoteData   string `json:"remoteData,omitempty"`
}
type client struct{ p Profile }

func profilePath() string {
	base, e := os.UserConfigDir()
	if e != nil {
		base = "."
	}
	return filepath.Join(identity.DataRoot(base), "client-profiles.json")
}
func loadProfile(name, data string) (Profile, error) {
	if name == "" {
		if data == "" {
			data = defaultData()
		}
		abs, e := filepath.Abs(data)
		return Profile{Name: "local", Data: abs}, e
	}
	b, e := os.ReadFile(profilePath())
	if e != nil {
		return Profile{}, e
	}
	var p map[string]Profile
	if e = json.Unmarshal(b, &p); e != nil {
		return Profile{}, e
	}
	v, ok := p[name]
	if !ok {
		return v, errors.New("unknown controller profile")
	}
	return v, nil
}

type envelope struct {
	Method       string          `json:"method"`
	Path         string          `json:"path"`
	Body         json.RawMessage `json:"body"`
	ControllerID string          `json:"controllerId"`
}

func (c client) do(ctx context.Context, method, path string, v any, out any) error {
	if !strings.HasPrefix(path, "/v1/") || strings.ContainsAny(path, "\r\n#") || strings.Contains(path, "..") {
		return errors.New("explicit /v1/ API path required")
	}
	var b []byte
	var e error
	if v != nil {
		b, e = json.Marshal(v)
		if e != nil {
			return e
		}
	}
	if c.p.SSH != "" {
		return c.ssh(ctx, envelope{method, path, b, c.p.ControllerID}, out)
	}
	address, tokenFile := c.p.URL, c.p.TokenFile
	expected := c.p.ControllerID
	if c.p.Data != "" {
		info, e := service.Load(c.p.Data)
		if e != nil {
			return fmt.Errorf("controller is not running; use axenra start --data %q: %w", c.p.Data, e)
		}
		address, tokenFile = info.URL, info.TokenFile
		if expected == "" {
			expected = info.InstanceID
		}
	}
	u, e := url.Parse(address)
	if e != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" {
		return errors.New("loopback HTTP controller address required")
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || !ip.IsLoopback() {
		return errors.New("use SSH forwarding, never expose the control listener")
	}
	token, e := os.ReadFile(tokenFile)
	if e != nil {
		return e
	}
	bearer := strings.TrimSpace(string(token))
	if len(bearer) < 32 || len(bearer) > 256 {
		return errors.New("invalid credential file")
	}
	httpClient := &http.Client{Timeout: 40 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("controller redirect refused") }}
	// Delegated triggers cannot read admin /health: identity is included on every API response.
	req, e := http.NewRequestWithContext(ctx, method, address+path, bytes.NewReader(b))
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", "application/json")
	if expected != "" {
		identity.SetHeader(req.Header, "Expected-Instance", expected)
	}
	resp, e := httpClient.Do(req)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(resp.Body, (16<<20)+1))
	if e != nil {
		return e
	}
	if len(raw) > 16<<20 {
		return errors.New("response budget exceeded")
	}
	got, pinErr := identity.Header(resp.Header, "Instance")
	if pinErr != nil || (expected != "" && got != expected) {
		return errors.New("controller identity changed; explicit enrollment required")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}
func posixQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
func (c client) ssh(ctx context.Context, e envelope, out any) error {
	if strings.HasPrefix(c.p.SSH, "-") || strings.ContainsAny(c.p.SSH, " \t\r\n") {
		return errors.New("invalid SSH alias")
	}
	if !strings.HasPrefix(c.p.RemoteCLI, "/") || !strings.HasPrefix(c.p.RemoteData, "/") {
		return errors.New("SSH control transport needs absolute POSIX remote CLI/data paths")
	}
	argv := []string{"-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ForwardAgent=no", "-o", "ConnectTimeout=10"}
	if c.p.SSHConfig != "" {
		argv = append(argv, "-F", c.p.SSHConfig)
	}
	command := posixQuote(c.p.RemoteCLI) + " control-rpc --data " + posixQuote(c.p.RemoteData)
	argv = append(argv, "--", c.p.SSH, command)
	raw, _ := json.Marshal(e)
	cmd := exec.CommandContext(ctx, "ssh", argv...)
	cmd.Env = processenv.SSH()
	cmd.Stdin = bytes.NewReader(raw)
	return runBounded(cmd, out)
}
func runBounded(cmd *exec.Cmd, out any) error {
	var stdout, stderr boundedOutput
	stdout.limit = 16 << 20
	stderr.limit = 32 << 10
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if e := cmd.Run(); e != nil {
		return fmt.Errorf("SSH controller transport: %w: %s", e, stderr.buf.String())
	}
	if stdout.exceeded {
		return errors.New("SSH output exceeded 16 MiB")
	}
	if out == nil {
		_, e := os.Stdout.Write(stdout.buf.Bytes())
		return e
	}
	return json.Unmarshal(stdout.buf.Bytes(), out)
}

type boundedOutput struct {
	buf      bytes.Buffer
	limit    int
	exceeded bool
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	n := len(p)
	left := b.limit - b.buf.Len()
	if n > left {
		b.exceeded = true
		p = p[:max(0, left)]
	}
	_, _ = b.buf.Write(p)
	return n, nil
}
func (c client) sshRun(ctx context.Context, action string, args []string, out any) error {
	if action != "wake" || strings.HasPrefix(c.p.SSH, "-") || strings.ContainsAny(c.p.SSH, " \t\r\n") || !strings.HasPrefix(c.p.RemoteCLI, "/") {
		return errors.New("invalid explicit remote launcher")
	}
	argv := []string{"-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ForwardAgent=no", "-o", "ConnectTimeout=10"}
	if c.p.SSHConfig != "" {
		argv = append(argv, "-F", c.p.SSHConfig)
	}
	command := posixQuote(c.p.RemoteCLI) + " " + action
	for _, a := range args {
		command += " " + posixQuote(a)
	}
	argv = append(argv, "--", c.p.SSH, command)
	cmd := exec.CommandContext(ctx, "ssh", argv...)
	cmd.Env = processenv.SSH()
	return runBounded(cmd, out)
}
func writeJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
func journalInput(id string, v any) error {
	dir := filepath.Join(filepath.Dir(profilePath()), "client-requests")
	raw, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	file := filepath.Join(dir, id+".json")
	if b, e := os.ReadFile(file); e == nil {
		if !bytes.Equal(b, raw) {
			return errors.New("local request ID was already used with different input")
		}
		return nil
	}
	return store.Atomic(file, raw, 0600)
}
