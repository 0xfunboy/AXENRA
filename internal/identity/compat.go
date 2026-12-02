package identity

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Env supports the previous release's explicit settings without exporting a
// secret into a second environment variable. New settings take precedence.
func Env(name string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	if strings.HasPrefix(name, "AXENRA_") {
		return os.Getenv("SVOLO_" + strings.TrimPrefix(name, "AXENRA_"))
	}
	return os.Getenv(name)
}

// DataRoot reuses an existing installation in place. It never copies a live
// registry or creates a second controller merely because the product was renamed.
func DataRoot(base string) string {
	next := filepath.Join(base, Slug)
	if _, e := os.Stat(filepath.Join(next, "instance.json")); e == nil {
		return next
	}
	if _, e := os.Stat(filepath.Join(next, "config.json")); e == nil {
		return next
	}
	legacy := filepath.Join(base, "svolo-go")
	for _, f := range []string{"instance.json", "config.json", "auth.token"} {
		if _, e := os.Stat(filepath.Join(legacy, f)); e == nil {
			return legacy
		}
	}
	return next
}
func SetHeader(h http.Header, suffix, value string) {
	h.Set("X-AXENRA-"+suffix, value)
	h.Set("X-Svolo-"+suffix, value)
}

// Header refuses contradictory values instead of silently ignoring an old pin.
func Header(h http.Header, suffix string) (string, error) {
	n, o := h.Get("X-AXENRA-"+suffix), h.Get("X-Svolo-"+suffix)
	if n != "" && o != "" && n != o {
		return "", errors.New("conflicting compatibility identity headers")
	}
	if n != "" {
		return n, nil
	}
	return o, nil
}
