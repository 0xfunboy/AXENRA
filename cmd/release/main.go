// Command release builds the UI and all application binaries with Go alone.
// It does not sign installers, certify a ChatGPT account or assert production readiness.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"axenra.local/app/internal/identity"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func command(env []string, args ...string) error {
	fmt.Println("go", strings.Join(args, " "))
	c := exec.Command("go", args...)
	c.Env = append(os.Environ(), env...)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	return c.Run()
}
func write(path string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(path), 0755); e != nil {
		return e
	}
	return os.WriteFile(path, append(b, '\n'), 0644)
}
func run() error {
	targets := flag.String("targets", "linux/amd64,linux/arm64,darwin/amd64,darwin/arm64,windows/amd64,windows/arm64", "comma-separated OS/architecture targets")
	verify := flag.Bool("verify", true, "run deterministic test suite and go vet before building")
	flag.Parse()
	root, e := os.Getwd()
	if e != nil {
		return e
	}
	if _, e = os.Stat("go.mod"); e != nil {
		return fmt.Errorf("run at repository root: %w", e)
	}
	if e = command([]string{"GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0"}, "build", "-trimpath", "-buildvcs=false", "-o", "internal/server/web/ui.wasm", "./cmd/axenra-ui"); e != nil {
		return e
	}
	goroot, e := exec.Command("go", "env", "GOROOT").Output()
	if e != nil {
		return e
	}
	base := strings.TrimSpace(string(goroot))
	loader := filepath.Join(base, "lib", "wasm", "wasm_exec.js")
	if _, e = os.Stat(loader); e != nil {
		loader = filepath.Join(base, "misc", "wasm", "wasm_exec.js")
	}
	b, e := os.ReadFile(loader)
	if e != nil {
		return e
	}
	if e = os.WriteFile("internal/server/web/wasm_exec.js", b, 0644); e != nil {
		return e
	}
	if *verify {
		if e = command(nil, "test", "-count=1", "./..."); e != nil {
			return e
		}
		if e = command(nil, "vet", "./..."); e != nil {
			return e
		}
	}
	type artifact struct {
		Target        string `json:"target"`
		Path          string `json:"path"`
		Size          int64  `json:"size"`
		SHA256        string `json:"sha256"`
		RuntimeTested bool   `json:"runtimeTested"`
	}
	artifacts := []artifact{}
	seen := map[string]bool{}
	for _, target := range strings.Split(*targets, ",") {
		parts := strings.Split(target, "/")
		if len(parts) != 2 || !regexp.MustCompile(`^(linux|darwin|windows)/(amd64|arm64)$`).MatchString(target) || seen[target] {
			return fmt.Errorf("invalid or duplicate target %q", target)
		}
		seen[target] = true
		name := "axenra"
		if parts[0] == "windows" {
			name += ".exe"
		}
		path := filepath.Join("release", "platforms", strings.ReplaceAll(target, "/", "-"), name)
		if e = os.MkdirAll(filepath.Dir(path), 0755); e != nil {
			return e
		}
		if e = command([]string{"GOOS=" + parts[0], "GOARCH=" + parts[1], "CGO_ENABLED=0"}, "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w", "-o", path, "./cmd/axenra"); e != nil {
			return e
		}
		b, e = os.ReadFile(path)
		if e != nil {
			return e
		}
		h := sha256.Sum256(b)
		artifacts = append(artifacts, artifact{Target: target, Path: filepath.ToSlash(path), Size: int64(len(b)), SHA256: hex.EncodeToString(h[:]), RuntimeTested: false})
	}
	if e = write("release/build.json", map[string]any{"name": identity.Name, "version": identity.Version, "builtAt": time.Now().UTC(), "go": runtime.Version(), "buildHost": runtime.GOOS + "/" + runtime.GOARCH, "cgoEnabled": false, "productionQualified": false, "qualification": "See docs/VALIDATION.md. A successful build is not a runtime qualification.", "artifacts": artifacts}); e != nil {
		return e
	}
	catalog, e := exec.Command("go", "run", "./cmd/axenra", "catalog").Output()
	if e != nil {
		return e
	}
	if e = os.WriteFile("schemas/tools.json", catalog, 0644); e != nil {
		return e
	}
	// Route inventory is discovery documentation, not a generated OpenAPI validator.
	routes := map[string]bool{}
	rx := regexp.MustCompile(`"(/v1/[a-zA-Z0-9/_-]+)"`)
	filepath.WalkDir(filepath.Join(root, "internal", "server"), func(path string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if !d.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			b, _ := os.ReadFile(path)
			for _, m := range rx.FindAllSubmatch(b, -1) {
				routes[string(m[1])] = true
			}
		}
		return nil
	})
	list := []string{}
	for p := range routes {
		list = append(list, p)
	}
	sort.Strings(list)
	if e = write("schemas/routes.json", map[string]any{"description": "Source route inventory, including explicit retired-route denials; see API.md for contracts.", "paths": list}); e != nil {
		return e
	}
	var sums strings.Builder
	for _, a := range artifacts {
		fmt.Fprintf(&sums, "%s  %s\n", a.SHA256, a.Path)
	}
	return os.WriteFile("release/SHA256SUMS", []byte(sums.String()), 0644)
}
