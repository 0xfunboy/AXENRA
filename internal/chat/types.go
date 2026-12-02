// Package chat controls only ordinary ChatGPT browser conversations.
// It does not implement inference APIs, sampling, Codex or hosted agent runs.
package chat

import (
	"axenra.local/app/internal/store"
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var ErrNotFound = errors.New("chat or request not found")
var ErrConflict = errors.New("request, revision or control conflict")
var ErrPaused = errors.New("automation paused by human")
var conversationPath = regexp.MustCompile(`^/(?:g/[A-Za-z0-9_-]+/)?c/[A-Za-z0-9-]+/?$`)

func ValidConversation(s string) bool {
	if s == "" || s == "https://chatgpt.com/" {
		return true
	}
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.Host == "chatgpt.com" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && conversationPath.MatchString(u.Path)
}

type Binding struct {
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	Account            string    `json:"account"`
	URL                string    `json:"url"`
	Session            string    `json:"session"`
	AdditionalSessions []string  `json:"additionalSessions,omitempty"`
	HostID             string    `json:"hostId,omitempty"`
	RemoteSession      string    `json:"remoteSession,omitempty"`
	InstanceID         string    `json:"instanceId,omitempty"`
	Revision           uint64    `json:"revision"`
	Epoch              uint64    `json:"epoch"`
	Paused             bool      `json:"paused"`
	Pinned             bool      `json:"pinned"`
	Created            time.Time `json:"created"`
	Updated            time.Time `json:"updated"`
}

func (b Binding) Validate() error {
	if !store.ValidID(b.ID) || !store.ValidID(b.Session) || !store.ValidID(b.Account) {
		return errors.New("chat, account and workspace session IDs are required")
	}
	if !ValidConversation(b.URL) {
		return errors.New("only an exact ordinary ChatGPT conversation URL is allowed")
	}
	if b.HostID != "" && (!store.ValidID(b.HostID) || !store.ValidID(b.RemoteSession) || b.InstanceID == "") {
		return errors.New("remote host, session and pinned daemon identity required")
	}
	seen := map[string]bool{b.Session: true}
	if len(b.AdditionalSessions) > 15 {
		return errors.New("at most 16 explicitly allowed workspaces per conversation")
	}
	for _, sid := range b.AdditionalSessions {
		if !store.ValidID(sid) || seen[sid] {
			return errors.New("duplicate or invalid additional workspace")
		}
		seen[sid] = true
	}
	if len(b.Name) > 160 {
		return errors.New("chat name exceeds 160 bytes")
	}
	return nil
}

type Input struct {
	ID          string   `json:"id"`
	ChatID      string   `json:"chatId"`
	Revision    uint64   `json:"revision"`
	Text        string   `json:"text"`
	Attachments []string `json:"attachments,omitempty"`
}

func (i Input) Validate() error {
	if !store.ValidID(i.ID) || len(i.ID) > 96 || !store.ValidID(i.ChatID) || i.Revision == 0 {
		return errors.New("request ID, chat ID and binding revision required")
	}
	if strings.TrimSpace(i.Text) == "" || len(i.Text) > 100000 {
		return errors.New("text must contain 1..100000 bytes")
	}
	if len(i.Attachments) > 8 {
		return errors.New("at most 8 registered attachments")
	}
	for _, id := range i.Attachments {
		if !store.ValidID(id) {
			return errors.New("attachment IDs, never arbitrary paths, required")
		}
	}
	return nil
}

type Snapshot struct {
	TerminalEvidence string `json:"terminalEvidence,omitempty"`
	NativeApproval   bool   `json:"nativeApproval"`
	Uploading        bool   `json:"uploading"`
	PageError        string `json:"pageError,omitempty"`
	URL              string `json:"url"`
	Ready            bool   `json:"ready"`
	LoginRequired    bool   `json:"loginRequired"`
	Busy             bool   `json:"busy"`
	Draft            string `json:"draft"`
	UserCount        int    `json:"userCount"`
	AssistantCount   int    `json:"assistantCount"`
	LastUser         string `json:"lastUser"`
	LastUserID       string `json:"lastUserId"`
	LastAssistant    string `json:"lastAssistant"`
	LastAssistantID  string `json:"lastAssistantId"`
	SendAvailable    bool   `json:"sendAvailable"`
	Challenge        bool   `json:"challenge"`
}
type Delivery struct {
	Before      Snapshot
	MayHaveSent bool
}
type Record struct {
	Input
	Digest  string    `json:"digest"`
	State   string    `json:"state"`
	Binding Binding   `json:"binding"`
	Epoch   uint64    `json:"epoch"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Error   string    `json:"error,omitempty"`
	Before  Snapshot  `json:"before"`
	Last    Snapshot  `json:"last"`
	TurnID  string    `json:"turnId,omitempty"`
	SawBusy bool      `json:"sawBusy"`
}

func (r Record) Terminal() bool {
	switch r.State {
	case "completed", "not_sent", "unconfirmed", "interrupted", "cancelled":
		return true
	}
	return false
}

type Readiness struct {
	Transport  map[string]string `json:"transport,omitempty"`
	Controller bool              `json:"controller"`
	Browser    bool              `json:"browser"`
	Login      bool              `json:"login"`
	Composer   bool              `json:"composer"`
	Busy       bool              `json:"busy"`
	Draft      bool              `json:"draft"`
	Paused     bool              `json:"paused"`
	Ready      bool              `json:"ready"`
	Reason     string            `json:"reason,omitempty"`
	Connector  string            `json:"connector"`
}
type Driver interface {
	Ensure(context.Context, Binding) (Snapshot, error)
	Observe(context.Context, Binding) (Snapshot, error)
	Send(context.Context, Binding, string, []string) (Delivery, error)
	Stop(context.Context, Binding, Snapshot) error
	Focus(context.Context, Binding) error
	Screenshot(context.Context, Binding) (map[string]any, error)
	Input(context.Context, Binding, map[string]any) error
	Close() error
}

// Sessions is an explicit allowlist. Explorer focus is never tool authorization.
func (b Binding) Sessions() []string {
	out := []string{b.Session}
	return append(out, b.AdditionalSessions...)
}
func (b Binding) AllowsSession(sid string) bool {
	for _, v := range b.Sessions() {
		if v == sid {
			return true
		}
	}
	return false
}
