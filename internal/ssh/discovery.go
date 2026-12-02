package ssh

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// EditorSettings are references only. Discovery neither evaluates OpenSSH nor
// copies key material, executes VS Code settings or reads workspace-level tasks.
type EditorSettings struct {
	Source     string `json:"source"`
	ConfigFile string `json:"configFile,omitempty"`
	SSHBinary  string `json:"sshBinary,omitempty"`
	Error      string `json:"error,omitempty"`
}

// StripJSONC removes comments and trailing commas without corrupting quoted URLs,
// Windows paths, escaped quotes or comment-looking text inside a JSON string.
func StripJSONC(in []byte) ([]byte, error) {
	if len(in) > 1<<20 {
		return nil, errors.New("settings exceed 1 MiB")
	}
	out := make([]byte, 0, len(in))
	quoted, escape := false, false
	for i := 0; i < len(in); i++ {
		c := in[i]
		if quoted {
			out = append(out, c)
			if escape {
				escape = false
			} else if c == '\\' {
				escape = true
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		if c == '"' {
			quoted = true
			out = append(out, c)
			continue
		}
		if c == '/' && i+1 < len(in) && in[i+1] == '/' {
			for i < len(in) && in[i] != '\n' {
				i++
			}
			out = append(out, '\n')
			continue
		}
		if c == '/' && i+1 < len(in) && in[i+1] == '*' {
			i += 2
			for i+1 < len(in) && !(in[i] == '*' && in[i+1] == '/') {
				i++
			}
			if i+1 >= len(in) {
				return nil, errors.New("unterminated settings comment")
			}
			i++
			out = append(out, ' ')
			continue
		}
		out = append(out, c)
	}
	if quoted {
		return nil, errors.New("unterminated settings string")
	}
	in = out
	out = nil
	quoted = false
	escape = false
	for i, c := range in {
		if quoted {
			out = append(out, c)
			if escape {
				escape = false
			} else if c == '\\' {
				escape = true
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		if c == '"' {
			quoted = true
		}
		if c == ',' {
			j := i + 1
			for j < len(in) && strings.ContainsRune(" \r\n\t", rune(in[j])) {
				j++
			}
			if j < len(in) && (in[j] == '}' || in[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out, nil
}
func ReadEditorSettings(path string) (EditorSettings, error) {
	v := EditorSettings{Source: path}
	f, e := os.Stat(path)
	if e != nil {
		return v, e
	}
	if !f.Mode().IsRegular() || f.Size() > 1<<20 {
		return v, errors.New("settings must be a regular file at most 1 MiB")
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return v, e
	}
	b, e = StripJSONC(b)
	if e != nil {
		return v, e
	}
	var m map[string]json.RawMessage
	if e = json.Unmarshal(b, &m); e != nil {
		return v, e
	}
	if b := m["remote.SSH.configFile"]; b != nil {
		_ = json.Unmarshal(b, &v.ConfigFile)
	}
	if b := m["remote.SSH.path"]; b != nil {
		_ = json.Unmarshal(b, &v.SSHBinary)
	}
	for _, p := range []*string{&v.ConfigFile, &v.SSHBinary} {
		for _, k := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA"} {
			*p = strings.ReplaceAll(*p, "${env:"+k+"}", os.Getenv(k))
		}
		if strings.Contains(*p, "${") {
			return v, errors.New("unresolved editor variable; choose explicit path")
		}
		if *p != "" && strings.HasPrefix(*p, "~") {
			x, e := ExpandPath(*p)
			if e != nil {
				return v, e
			}
			*p = x
		}
	}
	return v, nil
}
func Discover() []EditorSettings {
	home, e := os.UserHomeDir()
	if e != nil {
		return []EditorSettings{{Error: e.Error()}}
	}
	out := []EditorSettings{}
	config := filepath.Join(home, ".ssh", "config")
	if _, e = os.Stat(config); e == nil {
		out = append(out, EditorSettings{Source: "OpenSSH", ConfigFile: config})
	}
	var base string
	switch runtime.GOOS {
	case "windows":
		base = os.Getenv("APPDATA")
	case "darwin":
		base = filepath.Join(home, "Library", "Application Support")
	default:
		base = os.Getenv("XDG_CONFIG_HOME")
		if base == "" {
			base = filepath.Join(home, ".config")
		}
	}
	for _, name := range []string{"Code", "Code - Insiders", "VSCodium"} {
		u := filepath.Join(base, name, "User")
		paths := []string{filepath.Join(u, "settings.json")}
		profiles, _ := filepath.Glob(filepath.Join(u, "profiles", "*", "settings.json"))
		if len(profiles) > 32 {
			profiles = profiles[:32]
		}
		paths = append(paths, profiles...)
		for _, p := range paths {
			v, e := ReadEditorSettings(p)
			if os.IsNotExist(e) {
				continue
			}
			if e != nil {
				v.Error = e.Error()
			}
			out = append(out, v)
		}
	}
	return out
}
