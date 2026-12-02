package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var actionBlockRegex = regexp.MustCompile("(?s)```(?:json:)?axenra-action\\s*(.*?)\\s*```")

type GemrouterConfig struct {
	BaseURL       string `json:"baseUrl"`
	APIKey        string `json:"apiKey"`
	Model         string `json:"model"`
	PublicURL     string `json:"publicUrl"`
	WorkspaceRoot string `json:"workspaceRoot"`
	APIBase       string `json:"apiBase"`
}

type gemMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type actionRequest struct {
	Action string `json:"action"`

	// connector
	ChatID  string `json:"chatId"`
	Label   string `json:"label"`
	BaseURL string `json:"baseUrl"`

	// file
	Session     string `json:"session"`
	Path        string `json:"path"`
	Content     string `json:"content"`
	Destination string `json:"destination"`

	// task profile
	Name         string `json:"name"`
	Goal         string `json:"goal"`
	Instructions string `json:"instructions"`
	Knowledge    string `json:"knowledge"`

	// job
	Program string   `json:"program"`
	Args    []string `json:"args"`
}

type GemrouterDriver struct {
	cfg        GemrouterConfig
	mu         sync.Mutex
	history    map[string][]gemMessage
	lastReply  map[string]string
	lastUser   map[string]string
	turnCount  map[string]int
	httpClient *http.Client
}

func loadGemrouterConfig() GemrouterConfig {
	cfg := GemrouterConfig{
		Model:   "gpt-4o-mini",
		APIBase: "http://127.0.0.1:7335",
	}
	home, err := os.UserHomeDir()
	if err == nil {
		p := filepath.Join(home, ".config", "axenra", "gemrouter.json")
		if b, err := os.ReadFile(p); err == nil {
			_ = json.Unmarshal(b, &cfg)
		}
	}
	if v := os.Getenv("GEMROUTER_BASE_URL"); v != "" {
		cfg.BaseURL = v
	}
	if v := os.Getenv("GEMROUTER_API_KEY"); v != "" {
		cfg.APIKey = v
	}
	if v := os.Getenv("GEMROUTER_MODEL"); v != "" {
		cfg.Model = v
	}
	if v := os.Getenv("AXENRA_PUBLIC_URL"); v != "" {
		cfg.PublicURL = v
	}
	if v := os.Getenv("AXENRA_WORKSPACE_ROOT"); v != "" {
		cfg.WorkspaceRoot = v
	}
	if v := os.Getenv("AXENRA_API_BASE"); v != "" {
		cfg.APIBase = v
	}
	if cfg.APIBase == "" {
		cfg.APIBase = "http://127.0.0.1:7335"
	}
	return cfg
}

func NewGemrouterDriver() *GemrouterDriver {
	return &GemrouterDriver{
		cfg:        loadGemrouterConfig(),
		history:    make(map[string][]gemMessage),
		lastReply:  make(map[string]string),
		lastUser:   make(map[string]string),
		turnCount:  make(map[string]int),
		httpClient: &http.Client{Timeout: 90 * time.Second},
	}
}

func buildSystemPrompt(b Binding, cfg GemrouterConfig) string {
	var sb strings.Builder
	modelName := cfg.Model
	if modelName == "" {
		modelName = "configured model"
	}
	workspaceRoot := cfg.WorkspaceRoot
	if workspaceRoot == "" {
		workspaceRoot = "the authorized workspace root"
	}
	publicURL := cfg.PublicURL
	if publicURL == "" {
		publicURL = "http://127.0.0.1:7335"
	}
	chatExample := b.ID
	if chatExample == "" {
		chatExample = "<chatId>"
	}
	sessionExample := b.Session
	if sessionExample == "" {
		sessionExample = "<sessionId>"
	}

	sb.WriteString(fmt.Sprintf("You are the operational AI assistant embedded in AXENRA (model: %s).\n", modelName))
	sb.WriteString("You help the operator configure, inspect, and execute authorized workspace, job, MCP connector, and browser-task operations.\n\n")

	sb.WriteString("=== RESPONSE STYLE & USER EXPERIENCE ===\n")
	sb.WriteString("- Respond in clear, concise, professional prose matching the operator's language (default English).\n")
	sb.WriteString("- NEVER return bare JSON without an accompanying explanation.\n")
	sb.WriteString("- When the operator asks for explanations or guidance, give a structured and thorough answer.\n\n")

	sb.WriteString("=== CURRENT SESSION CONTEXT ===\n")
	sb.WriteString(fmt.Sprintf("- Chat ID: %s (%s)\n", b.ID, b.Name))
	sb.WriteString(fmt.Sprintf("- Default Workspace Session ID: %s\n", b.Session))
	sb.WriteString(fmt.Sprintf("- Workspace Root: %s\n", workspaceRoot))
	sb.WriteString(fmt.Sprintf("- Controller Public Endpoint: %s\n\n", publicURL))

	sb.WriteString("=== CONFIGURATION KNOWLEDGE BASE & SCHEMAS ===\n")
	home, err := os.UserHomeDir()
	if err == nil {
		kDir := filepath.Join(home, ".config", "axenra", "knowledge")
		entries, err := os.ReadDir(kDir)
		if err == nil {
			for _, entry := range entries {
				if entry.IsDir() || (!strings.HasSuffix(entry.Name(), ".md") && !strings.HasSuffix(entry.Name(), ".json")) {
					continue
				}
				data, err := os.ReadFile(filepath.Join(kDir, entry.Name()))
				if err == nil && len(data) > 0 {
					sb.WriteString(fmt.Sprintf("\n--- KNOWLEDGE FILE: %s ---\n", entry.Name()))
					sb.Write(data)
					sb.WriteString("\n")
				}
			}
		}
	}

	sb.WriteString("\n=== OPERATIONAL PROTOCOL ===\n")
	sb.WriteString("When the operator asks to set up or configure a workflow:\n")
	sb.WriteString("1. **Clarify Ambiguities**: if requirements are incomplete or ambiguous, state your assumptions and ask brief clarifying questions.\n")
	sb.WriteString("2. **JSON Transparency**: always present proposed configurations in a ````json:axenra-config ... ```` block accompanied by an explanation.\n")
	sb.WriteString("3. **Direct Execution**: only when explicitly asked to execute a supported operation (create connector, save file, create task profile, run job), include a ````json:axenra-action ... ```` block.\n\n")

	sb.WriteString("Supported ````json:axenra-action formats:\n")
	sb.WriteString("a) Create MCP Connector:\n")
	sb.WriteString(fmt.Sprintf("```json:axenra-action\n{\"action\": \"create_connector\", \"label\": \"Connector Label\", \"chatId\": %q, \"baseUrl\": %q}\n```\n\n", chatExample, publicURL))
	sb.WriteString("b) Create Task Profile:\n")
	sb.WriteString("```json:axenra-action\n{\"action\": \"create_task_profile\", \"name\": \"Profile Name\", \"goal\": \"Goal\", \"instructions\": \"Instructions\", \"knowledge\": \"Contextual knowledge\"}\n```\n\n")
	sb.WriteString("c) Save / Write File:\n")
	sb.WriteString(fmt.Sprintf("```json:axenra-action\n{\"action\": \"save_file\", \"path\": \"relative/path.ext\", \"content\": \"file contents\", \"session\": %q}\n```\n\n", sessionExample))
	sb.WriteString("d) Read File:\n")
	sb.WriteString(fmt.Sprintf("```json:axenra-action\n{\"action\": \"read_file\", \"path\": \"relative/path.ext\", \"session\": %q}\n```\n\n", sessionExample))
	sb.WriteString("e) Run Job in Workspace:\n")
	sb.WriteString(fmt.Sprintf("```json:axenra-action\n{\"action\": \"run_job\", \"program\": \"go\", \"args\": [\"test\", \"./...\"], \"session\": %q}\n```\n\n", sessionExample))

	sb.WriteString("=== SECURITY BOUNDARIES ===\n")
	sb.WriteString(fmt.Sprintf("- NEVER escape the authorized workspace (%s). Reject any path traversal attempts (`..`).\n", workspaceRoot))
	sb.WriteString("- NEVER read or expose private tokens, SSH keys, or credential stores.\n")
	sb.WriteString("- For destructive operations not explicitly requested, ask for explicit confirmation before executing.\n")

	return sb.String()
}

func getLocalToken() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(home, ".config", "axenra", "auth.token"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func executeAxenraAction(ctx context.Context, cfg GemrouterConfig, act actionRequest, defaultChatId, defaultSession string) (string, error) {
	token := getLocalToken()
	if token == "" {
		return "", errors.New("auth.token not found")
	}

	client := &http.Client{Timeout: 30 * time.Second}
	apiBase := strings.TrimRight(cfg.APIBase, "/")
	if apiBase == "" {
		apiBase = "http://127.0.0.1:7335"
	}

	// Security path confinement
	if act.Path != "" {
		clean := filepath.Clean(act.Path)
		if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			return "", fmt.Errorf("security violation: disallowed path (%s)", act.Path)
		}
		if strings.Contains(clean, ".config/axenra") || strings.Contains(clean, ".ssh") {
			return "", errors.New("security violation: access to sensitive configuration directories is denied")
		}
	}

	session := act.Session
	if session == "" {
		session = defaultSession
	}
	chatID := act.ChatID
	if chatID == "" {
		chatID = defaultChatId
	}

	normAction := strings.ToLower(strings.TrimSpace(act.Action))
	switch normAction {
	case "create_connector", "connector":
		if act.BaseURL == "" {
			if cfg.PublicURL != "" {
				act.BaseURL = cfg.PublicURL
			} else {
				act.BaseURL = apiBase
			}
		}
		if act.Label == "" {
			act.Label = "MCP Connector"
		}
		payload := map[string]string{
			"chatId":  chatID,
			"label":   act.Label,
			"baseUrl": act.BaseURL,
		}
		bodyBytes, _ := json.Marshal(payload)
		req, _ := http.NewRequestWithContext(ctx, "POST", apiBase+"/v1/connectors", bytes.NewReader(bodyBytes))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		respBytes, _ := io.ReadAll(resp.Body)
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", fmt.Errorf("API error %d: %s", resp.StatusCode, string(respBytes))
		}
		var out struct {
			ID  string `json:"id"`
			URL string `json:"url"`
		}
		_ = json.Unmarshal(respBytes, &out)
		return fmt.Sprintf("- **Action**: `create_connector`\n- **Label**: `%s`\n- **ID**: `%s`\n- **MCP URL**: `%s`\n- **Status**: Connector registered and active", act.Label, out.ID, out.URL), nil

	case "create_task_profile", "task_profile", "task-profile":
		payload := map[string]any{
			"name":         act.Name,
			"goal":         act.Goal,
			"instructions": act.Instructions,
			"knowledge":    act.Knowledge,
		}
		bodyBytes, _ := json.Marshal(payload)
		req, _ := http.NewRequestWithContext(ctx, "POST", apiBase+"/v1/task-profiles", bytes.NewReader(bodyBytes))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		respBytes, _ := io.ReadAll(resp.Body)
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", fmt.Errorf("API error %d: %s", resp.StatusCode, string(respBytes))
		}
		var out struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		_ = json.Unmarshal(respBytes, &out)
		return fmt.Sprintf("- **Action**: `create_task_profile`\n- **Name**: `%s`\n- **ID**: `%s`\n- **Status**: Task profile saved and available in UI", out.Name, out.ID), nil

	case "save_file", "save", "write", "write_file":
		payload := map[string]any{
			"session":          session,
			"action":           "save",
			"path":             act.Path,
			"content":          act.Content,
			"expectedRevision": "missing",
		}
		bodyBytes, _ := json.Marshal(payload)
		req, _ := http.NewRequestWithContext(ctx, "POST", apiBase+"/v1/files", bytes.NewReader(bodyBytes))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		respBytes, _ := io.ReadAll(resp.Body)
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			// If conflict (file already existed), try reading it first to get revision
			readPayload := map[string]any{"session": session, "action": "read", "path": act.Path}
			rBytes, _ := json.Marshal(readPayload)
			rReq, _ := http.NewRequestWithContext(ctx, "POST", apiBase+"/v1/files", bytes.NewReader(rBytes))
			rReq.Header.Set("Authorization", "Bearer "+token)
			rReq.Header.Set("Content-Type", "application/json")
			rResp, rErr := client.Do(rReq)
			if rErr == nil && rResp.StatusCode == 200 {
				var rOut struct {
					Revision string `json:"revision"`
				}
				_ = json.NewDecoder(rResp.Body).Decode(&rOut)
				rResp.Body.Close()
				if rOut.Revision != "" {
					payload["expectedRevision"] = rOut.Revision
					retryBytes, _ := json.Marshal(payload)
					retryReq, _ := http.NewRequestWithContext(ctx, "POST", apiBase+"/v1/files", bytes.NewReader(retryBytes))
					retryReq.Header.Set("Authorization", "Bearer "+token)
					retryReq.Header.Set("Content-Type", "application/json")
					retryResp, retryErr := client.Do(retryReq)
					if retryErr == nil && retryResp.StatusCode == 200 {
						defer retryResp.Body.Close()
						return fmt.Sprintf("- **Action**: `save_file`\n- **File**: `%s` (updated)\n- **Workspace Session**: `%s`\n- **Status**: File written atomically", act.Path, session), nil
					}
				}
			}
			return "", fmt.Errorf("API error %d: %s", resp.StatusCode, string(respBytes))
		}
		return fmt.Sprintf("- **Action**: `save_file`\n- **File**: `%s` (created)\n- **Workspace Session**: `%s`\n- **Status**: File written atomically", act.Path, session), nil

	case "read_file", "read":
		payload := map[string]any{
			"session": session,
			"action":  "read",
			"path":    act.Path,
		}
		bodyBytes, _ := json.Marshal(payload)
		req, _ := http.NewRequestWithContext(ctx, "POST", apiBase+"/v1/files", bytes.NewReader(bodyBytes))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		respBytes, _ := io.ReadAll(resp.Body)
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", fmt.Errorf("API error %d: %s", resp.StatusCode, string(respBytes))
		}
		var out struct {
			Content  string `json:"content"`
			Revision string `json:"revision"`
		}
		_ = json.Unmarshal(respBytes, &out)
		snippet := out.Content
		if len(snippet) > 2000 {
			snippet = snippet[:2000] + "\n... [truncated at 2000 bytes]"
		}
		return fmt.Sprintf("- **Action**: `read_file`\n- **File**: `%s`\n- **Revision**: `%s`\n```\n%s\n```", act.Path, out.Revision, snippet), nil

	case "list", "list_files":
		payload := map[string]any{
			"session": session,
			"action":  "list",
			"path":    act.Path,
		}
		bodyBytes, _ := json.Marshal(payload)
		req, _ := http.NewRequestWithContext(ctx, "POST", apiBase+"/v1/files", bytes.NewReader(bodyBytes))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		respBytes, _ := io.ReadAll(resp.Body)
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", fmt.Errorf("API error %d: %s", resp.StatusCode, string(respBytes))
		}
		var out struct {
			Entries []struct {
				Name      string `json:"name"`
				Directory bool   `json:"directory"`
				Size      int64  `json:"size"`
			} `json:"entries"`
		}
		_ = json.Unmarshal(respBytes, &out)
		var names []string
		for _, e := range out.Entries {
			prefix := "FILE"
			if e.Directory {
				prefix = "DIR"
			}
			names = append(names, fmt.Sprintf("- [%s] %s", prefix, e.Name))
			if len(names) >= 30 {
				names = append(names, "... [additional entries omitted]")
				break
			}
		}
		return fmt.Sprintf("- **Action**: `list_files`\n- **Directory**: `%s`\n- **Entries**:\n%s", act.Path, strings.Join(names, "\n")), nil

	case "run_job", "job":
		payload := map[string]any{
			"session": session,
			"program": act.Program,
			"args":    act.Args,
		}
		bodyBytes, _ := json.Marshal(payload)
		req, _ := http.NewRequestWithContext(ctx, "POST", apiBase+"/v1/jobs", bytes.NewReader(bodyBytes))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		respBytes, _ := io.ReadAll(resp.Body)
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", fmt.Errorf("API error %d: %s", resp.StatusCode, string(respBytes))
		}
		var out struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(respBytes, &out)
		return fmt.Sprintf("- **Action**: `run_job`\n- **Command**: `%s %s`\n- **Job ID**: `%s`\n- **Status**: Started", act.Program, strings.Join(act.Args, " "), out.ID), nil

	default:
		return "", fmt.Errorf("unrecognized action: %s", act.Action)
	}
}

func (g *GemrouterDriver) Ensure(ctx context.Context, b Binding) (Snapshot, error) {
	g.mu.Lock()
	count := g.turnCount[b.ID]
	lastUser := g.lastUser[b.ID]
	lastReply := g.lastReply[b.ID]
	g.mu.Unlock()

	return Snapshot{
		Ready:            true,
		SendAvailable:    true,
		URL:              g.cfg.BaseURL,
		UserCount:        count,
		AssistantCount:   count,
		LastUser:         lastUser,
		LastAssistant:    lastReply,
		LastAssistantID:  fmt.Sprintf("gem-%s-%d", b.ID, count),
		TerminalEvidence: "ready",
	}, nil
}

func (g *GemrouterDriver) Send(ctx context.Context, b Binding, text string, files []string) (Delivery, error) {
	g.mu.Lock()
	prevCount := g.turnCount[b.ID]
	before := Snapshot{
		Ready:          true,
		SendAvailable:  true,
		URL:            g.cfg.BaseURL,
		UserCount:      prevCount,
		AssistantCount: prevCount,
		LastUser:       g.lastUser[b.ID],
		LastAssistant:  g.lastReply[b.ID],
	}

	if strings.TrimSpace(g.cfg.BaseURL) == "" || strings.TrimSpace(g.cfg.APIKey) == "" {
		g.mu.Unlock()
		return Delivery{Before: before, MayHaveSent: false}, errors.New("gemrouter driver is not configured: set GEMROUTER_BASE_URL and GEMROUTER_API_KEY or ~/.config/axenra/gemrouter.json")
	}

	hist := g.history[b.ID]
	sysPrompt := buildSystemPrompt(b, g.cfg)
	if len(hist) == 0 {
		hist = append(hist, gemMessage{Role: "system", Content: sysPrompt})
	} else {
		hist[0] = gemMessage{Role: "system", Content: sysPrompt}
	}
	hist = append(hist, gemMessage{Role: "user", Content: text})
	g.history[b.ID] = hist
	g.lastUser[b.ID] = text
	g.mu.Unlock()

	reqBody := map[string]any{
		"model":    g.cfg.Model,
		"messages": hist,
	}
	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return Delivery{Before: before, MayHaveSent: false}, err
	}

	endpoint := strings.TrimRight(g.cfg.BaseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return Delivery{Before: before, MayHaveSent: false}, err
	}
	req.Header.Set("Authorization", "Bearer "+g.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := g.httpClient.Do(req)
	if err != nil {
		return Delivery{Before: before, MayHaveSent: false}, fmt.Errorf("gemrouter error: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return Delivery{Before: before, MayHaveSent: true}, err
	}

	if resp.StatusCode != http.StatusOK {
		return Delivery{Before: before, MayHaveSent: false}, fmt.Errorf("gemrouter HTTP %d: %s", resp.StatusCode, string(respBytes))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return Delivery{Before: before, MayHaveSent: true}, fmt.Errorf("gemrouter json parse: %w", err)
	}

	if parsed.Error != nil && parsed.Error.Message != "" {
		return Delivery{Before: before, MayHaveSent: false}, errors.New(parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return Delivery{Before: before, MayHaveSent: true}, errors.New("gemrouter empty choices")
	}

	replyContent := parsed.Choices[0].Message.Content

	// Detect and execute action blocks
	matches := actionBlockRegex.FindAllStringSubmatch(replyContent, -1)
	if len(matches) > 0 {
		for _, m := range matches {
			rawJSON := strings.TrimSpace(m[1])
			var act actionRequest
			if err := json.Unmarshal([]byte(rawJSON), &act); err != nil {
				replyContent += fmt.Sprintf("\n\n> **AXENRA action parse error**: %v", err)
				continue
			}
			result, err := executeAxenraAction(ctx, g.cfg, act, b.ID, b.Session)
			if err != nil {
				replyContent += fmt.Sprintf("\n\n> **AXENRA action failed**: %v", err)
			} else {
				replyContent += fmt.Sprintf("\n\n---\n**Action executed on AXENRA:**\n%s", result)
			}
		}
	} else {
		trimmed := strings.TrimSpace(replyContent)
		if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
			var rawMap map[string]any
			if err := json.Unmarshal([]byte(trimmed), &rawMap); err == nil {
				var act actionRequest
				_ = json.Unmarshal([]byte(trimmed), &act)
				if act.Action == "" {
					if _, hasLabel := rawMap["label"]; hasLabel && (rawMap["chatId"] != nil || rawMap["baseUrl"] != nil) {
						act.Action = "create_connector"
					} else if _, hasGoal := rawMap["goal"]; hasGoal {
						act.Action = "create_task_profile"
					} else if _, hasContent := rawMap["content"]; hasContent && rawMap["path"] != nil {
						act.Action = "save_file"
					}
				}
				if act.Action != "" {
					result, err := executeAxenraAction(ctx, g.cfg, act, b.ID, b.Session)
					if err == nil {
						replyContent = fmt.Sprintf("Prepared and executed the requested configuration:\n\n```json:axenra-config\n%s\n```\n\n---\n**Action executed on AXENRA:**\n%s", trimmed, result)
					}
				}
			}
		}
	}

	g.mu.Lock()
	g.history[b.ID] = append(g.history[b.ID], gemMessage{Role: "assistant", Content: replyContent})
	g.lastReply[b.ID] = replyContent
	g.turnCount[b.ID] = prevCount + 1
	g.mu.Unlock()

	return Delivery{Before: before, MayHaveSent: true}, nil
}

func (g *GemrouterDriver) Observe(ctx context.Context, b Binding) (Snapshot, error) {
	g.mu.Lock()
	count := g.turnCount[b.ID]
	lastUser := g.lastUser[b.ID]
	lastReply := g.lastReply[b.ID]
	g.mu.Unlock()

	return Snapshot{
		Ready:            true,
		SendAvailable:    true,
		URL:              g.cfg.BaseURL,
		UserCount:        count,
		AssistantCount:   count,
		LastUser:         lastUser,
		LastAssistant:    lastReply,
		LastAssistantID:  fmt.Sprintf("gem-%s-%d", b.ID, count),
		TerminalEvidence: "completed",
	}, nil
}

func (g *GemrouterDriver) Stop(ctx context.Context, b Binding, s Snapshot) error {
	return nil
}

func (g *GemrouterDriver) Focus(ctx context.Context, b Binding) error {
	return nil
}

func (g *GemrouterDriver) Screenshot(ctx context.Context, b Binding) (map[string]any, error) {
	return map[string]any{"ok": true}, nil
}

func (g *GemrouterDriver) Input(ctx context.Context, b Binding, a map[string]any) error {
	return nil
}

func (g *GemrouterDriver) Close() error {
	return nil
}

type RouterDriver struct {
	browser   Driver
	gemrouter Driver
}

func NewRouterDriver(browser Driver, gemrouter Driver) Driver {
	return &RouterDriver{
		browser:   browser,
		gemrouter: gemrouter,
	}
}

func (d *RouterDriver) selectDriver(b Binding) Driver {
	if strings.Contains(b.URL, "/c/") {
		return d.browser
	}
	return d.gemrouter
}

func (d *RouterDriver) Ensure(ctx context.Context, b Binding) (Snapshot, error) {
	return d.selectDriver(b).Ensure(ctx, b)
}

func (d *RouterDriver) Observe(ctx context.Context, b Binding) (Snapshot, error) {
	return d.selectDriver(b).Observe(ctx, b)
}

func (d *RouterDriver) Send(ctx context.Context, b Binding, text string, files []string) (Delivery, error) {
	return d.selectDriver(b).Send(ctx, b, text, files)
}

func (d *RouterDriver) Stop(ctx context.Context, b Binding, s Snapshot) error {
	return d.selectDriver(b).Stop(ctx, b, s)
}

func (d *RouterDriver) Focus(ctx context.Context, b Binding) error {
	return d.selectDriver(b).Focus(ctx, b)
}

func (d *RouterDriver) Screenshot(ctx context.Context, b Binding) (map[string]any, error) {
	return d.selectDriver(b).Screenshot(ctx, b)
}

func (d *RouterDriver) Input(ctx context.Context, b Binding, a map[string]any) error {
	return d.selectDriver(b).Input(ctx, b, a)
}

func (d *RouterDriver) Close() error {
	if d.browser != nil {
		_ = d.browser.Close()
	}
	if d.gemrouter != nil {
		return d.gemrouter.Close()
	}
	return nil
}
