package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVSCodeTasksAreProcessBoundAndNoOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.json")
	args := []string{"--chat", "pinned-chat", "--profile", "desktop", "--cli", "/opt/axenra/bin/axenra", "--out", path}
	if e := vscodeCommand(args); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(path)
	var v struct {
		Tasks []map[string]any `json:"tasks"`
	}
	if json.Unmarshal(b, &v) != nil || len(v.Tasks) != 6 {
		t.Fatal(string(b))
	}
	for _, task := range v.Tasks {
		if task["type"] != "process" || task["command"] != "/opt/axenra/bin/axenra" {
			t.Fatal(task)
		}
	}
	if strings.Contains(string(b), "auth.token") {
		t.Fatal("secret in tasks")
	}
	if vscodeCommand(args) == nil {
		t.Fatal("existing tasks overwritten")
	}
}
func TestPOSIXRemotePathQuoting(t *testing.T) {
	v := posixQuote("/home/a's files/axenra")
	if v != "'/home/a'\"'\"'s files/axenra'" {
		t.Fatal(v)
	}
}
func TestBoundedOutputDrainsWithoutGrowth(t *testing.T) {
	b := boundedOutput{limit: 8}
	p := []byte(strings.Repeat("a", 100))
	n, e := b.Write(p)
	if n != 100 || e != nil || b.buf.Len() != 8 || !b.exceeded {
		t.Fatal(n, e, b)
	}
}
func TestWakeRefusesWrongExistingIdentityBeforeStart(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "instance-id.json"), []byte(`"actual"`), 0600)
	e := wakeCommand([]string{"--data", root, "--controller-id", "wrong"})
	if e == nil || !strings.Contains(e.Error(), "identity mismatch") {
		t.Fatal(e)
	}
}
