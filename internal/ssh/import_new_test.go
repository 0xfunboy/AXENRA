package ssh

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditorJSONCReferencesOnly(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "settings.json")
	os.WriteFile(p, []byte(`{ // comment
 "remote.SSH.configFile":"C:\\Users\\fun\\.ssh\\config",
 "remote.SSH.path":"C:\\Windows\\System32\\OpenSSH\\ssh.exe",
 "unrelated":"https://example.test/*not-comment*/", /* comment */
}`), 0600)
	v, e := ReadEditorSettings(p)
	if e != nil || v.ConfigFile != `C:\Users\fun\.ssh\config` || !strings.HasSuffix(v.SSHBinary, "ssh.exe") {
		t.Fatal(v, e)
	}
}
func TestJSONCDoesNotChangeQuotedContent(t *testing.T) {
	raw := []byte(`{"x":"// /* */ ,} \\\"", "a":[1,2,],}`)
	clean, e := StripJSONC(raw)
	if e != nil {
		t.Fatal(e)
	}
	var v map[string]any
	if json.Unmarshal(clean, &v) != nil {
		t.Fatal(string(clean))
	}
	if _, e = StripJSONC([]byte(`{/* unterminated`)); e == nil {
		t.Fatal("bad comment")
	}
}
func TestImportPinsIncludeSetAndRefusesDynamic(t *testing.T) {
	root := t.TempDir()
	inc := filepath.Join(root, "other.conf")
	os.WriteFile(inc, []byte("Host node-two\n HostName 127.0.0.2\n"), 0600)
	main := filepath.Join(root, "config")
	os.WriteFile(main, []byte("Host node-one *\n HostName 127.0.0.1\nInclude \""+filepath.ToSlash(inc)+"\"\n"), 0600)
	p, e := Preview(main)
	if e != nil || len(p.Files) != 2 || len(p.Aliases) != 2 {
		t.Fatal(p, e)
	}
	os.WriteFile(inc, []byte("Host node-three\n"), 0600)
	next, _ := Preview(main)
	if p.Digest == next.Digest {
		t.Fatal("include change undetected")
	}
	os.WriteFile(main, []byte("Include ${HOME}/secret.conf\n"), 0600)
	if _, e = Preview(main); e == nil {
		t.Fatal("dynamic include silently trusted")
	}
}
