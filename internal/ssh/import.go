package ssh

import (
	"axenra.local/app/internal/processenv"
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

type ConfigFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}
type ImportPreview struct {
	ConfigFile string       `json:"configFile"`
	Files      []ConfigFile `json:"files"`
	Aliases    []string     `json:"aliases"`
	Warnings   []string     `json:"warnings"`
	Digest     string       `json:"digest"`
}

// words handles OpenSSH-style quoted paths without interpreting shell expansions.
func words(s string) ([]string, error) {
	var out []string
	var b strings.Builder
	var quote rune
	escaped := false
	for _, r := range s {
		if escaped {
			b.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				b.WriteRune(r)
			}
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			continue
		}
		if r == '#' {
			break
		}
		if unicode.IsSpace(r) {
			if b.Len() > 0 {
				out = append(out, b.String())
				b.Reset()
			}
		} else {
			b.WriteRune(r)
		}
	}
	if quote != 0 || escaped {
		return nil, errors.New("unterminated SSH config quoting")
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out, nil
}
func ExpandPath(s string) (string, error) {
	if s == "~" || strings.HasPrefix(s, "~/") {
		h, e := os.UserHomeDir()
		if e != nil {
			return "", e
		}
		if s == "~" {
			s = h
		} else {
			s = filepath.Join(h, strings.TrimPrefix(s, "~/"))
		}
	}
	return filepath.Abs(s)
}
func Preview(path string) (ImportPreview, error) {
	path, e := ExpandPath(path)
	p := ImportPreview{ConfigFile: path, Aliases: []string{}, Files: []ConfigFile{}, Warnings: []string{"Configuration evaluation may execute Match exec / ProxyCommand. Trust all listed files before resolving or connecting. Private keys are referenced, never copied."}}
	if e != nil {
		return p, e
	}
	seen := map[string]bool{}
	aliases := map[string]bool{}
	var read func(string, int) error
	read = func(file string, depth int) error {
		if depth > 16 || len(seen) > 128 {
			return errors.New("SSH include budget exceeded")
		}
		abs, e := filepath.Abs(file)
		if e != nil {
			return e
		}
		if seen[abs] {
			return nil
		}
		seen[abs] = true
		info, e := os.Stat(abs)
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return errors.New("SSH config must be a bounded regular file")
		}
		b, e := os.ReadFile(abs)
		if e != nil {
			return e
		}
		h := sha256.Sum256(b)
		p.Files = append(p.Files, ConfigFile{abs, hex.EncodeToString(h[:])})
		scan := bufio.NewScanner(strings.NewReader(string(b)))
		scan.Buffer(make([]byte, 4096), 1<<20)
		for scan.Scan() {
			line := strings.TrimSpace(scan.Text())
			if i := strings.IndexByte(line, '='); i > 0 && !strings.ContainsAny(line[:i], " \t") {
				line = line[:i] + " " + line[i+1:]
			}
			w, e := words(line)
			if e != nil {
				return fmt.Errorf("%s: %w", abs, e)
			}
			if len(w) < 2 {
				continue
			}
			switch strings.ToLower(w[0]) {
			case "host":
				for _, a := range w[1:] {
					if aliasRE.MatchString(a) {
						aliases[a] = true
					}
				}
			case "include":
				for _, pat := range w[1:] {
					if strings.ContainsAny(pat, "$%`") {
						return fmt.Errorf("dynamic Include cannot be integrity-pinned: %s; use an explicit static Include in a reviewed config", pat)
					}
					if strings.HasPrefix(pat, "~/") {
						pat, e = ExpandPath(pat)
						if e != nil {
							return e
						}
					} else if !filepath.IsAbs(pat) {
						home, e := os.UserHomeDir()
						if e != nil {
							return e
						}
						pat = filepath.Join(home, ".ssh", pat)
					}
					matches, e := filepath.Glob(pat)
					if e != nil {
						return e
					}
					for _, f := range matches {
						if e = read(f, depth+1); e != nil {
							return e
						}
					}
				}
			}
		}
		return scan.Err()
	}
	if e = read(path, 0); e != nil {
		return p, e
	}
	for a := range aliases {
		p.Aliases = append(p.Aliases, a)
	}
	sort.Strings(p.Aliases)
	sort.Slice(p.Files, func(i, j int) bool { return p.Files[i].Path < p.Files[j].Path })
	b, _ := json.Marshal(p)
	h := sha256.Sum256(b)
	p.Digest = hex.EncodeToString(h[:])
	return p, nil
}
func (m *Manager) binary(h Host) string {
	if h.SSHBinary != "" {
		return h.SSHBinary
	}
	return m.Binary
}

type Resolved struct {
	Alias      string              `json:"alias"`
	ConfigFile string              `json:"configFile"`
	Values     map[string][]string `json:"values"`
}

func (m *Manager) ResolveHost(ctx context.Context, h Host, trustDigest string) (Resolved, error) {
	r := Resolved{Alias: h.Alias, ConfigFile: h.ConfigFile, Values: map[string][]string{}}
	if !aliasRE.MatchString(h.Alias) {
		return r, errors.New("invalid alias")
	}
	if h.ConfigFile == "" {
		home, e := os.UserHomeDir()
		if e != nil {
			return r, e
		}
		h.ConfigFile = filepath.Join(home, ".ssh", "config")
	}
	p, e := Preview(h.ConfigFile)
	if e != nil {
		return r, e
	}
	if trustDigest == "" || p.Digest != trustDigest {
		return r, errors.New("reviewed SSH config digest required; changed config cannot execute")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.binary(h), "-F", h.ConfigFile, "-G", "--", h.Alias)
	cmd.Env = processenv.SSH()
	b, e := cmd.Output()
	if e != nil {
		return r, e
	}
	if len(b) > 1<<20 {
		return r, errors.New("SSH resolution budget exceeded")
	}
	for _, line := range strings.Split(string(b), "\n") {
		key, value, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		switch key {
		case "hostname", "user", "port", "proxyjump", "proxycommand", "identityfile", "certificatefile", "identityagent", "identitiesonly", "stricthostkeychecking", "userknownhostsfile", "globalknownhostsfile":
			r.Values[key] = append(r.Values[key], strings.TrimSpace(value))
		}
	}
	return r, nil
}

// CheckTrust pins an explicitly imported configuration, including included files.
// Legacy hosts without an explicit file use the owner's manually maintained OpenSSH config.
func CheckTrust(h Host) error {
	if h.ConfigFile == "" {
		return nil
	}
	if h.ConfigDigest == "" {
		return errors.New("explicit SSH config has no reviewed digest; preview and import it before execution")
	}
	p, e := Preview(h.ConfigFile)
	if e != nil {
		return e
	}
	if p.Digest != h.ConfigDigest {
		return errors.New("SSH configuration or included files changed; review and re-import before connecting")
	}
	return nil
}
