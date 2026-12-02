# Architecture

## A single application module

`go.mod` defines `axenra.local/app`, with no third-party Go dependencies. `cmd/axenra` builds the executable used as desktop controller, local daemon, remote node, CLI and SSH RPC endpoint. `cmd/axenra-ui` compiles the control room to Go WebAssembly. `cmd/release` performs the complete build, while `cmd/smoke` checks a packaged binary with disposable state.

The implementation does not embed another application's source tree. The inherited Go domain packages are retained and refactored; conversation admission, browser observation, trigger credentials and reliable delivery are implemented in Go inside the same lifetime and storage model.

```text
Go/WASM control room     CLI / VS Code process tasks
          |                         |
          +---- private control API-+
                          |
                 Go application daemon
              /            |             \
   ChatGPT controller   approvals       SSH manager
          |                |                |
 private chat Chromium   tool router    pinned remote Go daemon
          |                |                |
 ordinary conversation <- public MCP -> explicit workspace roots
                           |
                 isolated work Chromium
```

The arrows are distinct channels, not implicit permissions. A message submission does not authorize every tool. A connector does not grant access to the admin API. An SSH alias does not authorize every remote directory. The exact target and trust evidence travel with the relevant operation.

## Browser and UI boundary

Go owns the conversation queue, credential scopes, transport, approvals, file revisions, process jobs, SSH import, project graph and UI state transitions. Chromium owns website rendering, authentication cookies and native browser interactions. Its Chrome DevTools Protocol is used by the Go CDP client.

The Go UI uses `syscall/js` to interact with the DOM. HTML and CSS supply layout; the bundled Go WebAssembly loader must match the compiler version. A small bootstrap instantiates the embedded UI module. The chat adapter contains narrow JavaScript expressions owned by Go because page DOM access occurs in Chromium. There is no general application JavaScript framework or Node service.

The control room is an app-mode Chromium window. ChatGPT can be focused in its own native window; the control room can also display screenshots and forward explicit human input. This is not a native embedded Electron `WebContentsView`, nor a zero-latency video surface. The native window remains the complete source of website features and authentication controls.

## Package responsibilities

| Package | Authority |
|---|---|
| `internal/chat` | Bindings, immutable inputs, durable state machine, browser driver and exact-turn observation |
| `internal/control` | Trigger-grant lifecycle and action/chat allowlists |
| `internal/approval` | Expiring single-action approvals and cancellation |
| `internal/server` | Admin routing, public MCP boundary, session pins, remote routing and UI assets |
| `internal/browser`, `internal/cdp` | Work-browser ownership and managed Chromium/CDP transport |
| `internal/ssh` | Reviewed configuration, OpenSSH processes, reconnect policy and explicit deployment |
| `internal/workspace`, `internal/jobs`, `internal/transfer` | Root confinement, revisions, explicit execution and bounded transfers |
| `internal/atp`, `internal/project`, `internal/gitops` | Native Go plans, board/issues and reviewed Git operations |
| `internal/store`, `internal/vault` | Persistence/locking/event journal and protected credential storage |
| `internal/tunnel` | Reviewed tools-only named tunnel process |
| `internal/cli` | Discovery, identity-pinned RPC, launcher and VS Code task generation |

Browser settings reject an Electron bridge mode. The former provider loop and inference runtime packages have been removed. Approval handling is independent of inference, so MCP calls do not need an internal agent to authorize or execute tools.

## Identity, not window focus

There are separate identifiers for the controller, host, remote daemon, workspace definition, browser account profile, conversation binding, input request, assistant turn, tool approval and process job. They are not interchangeable.

A chat binding contains a primary session and up to fifteen additional explicitly allowed sessions. Remote sessions carry the expected daemon identity and a hash of the registered workspace definition. Changing the directory dropdown affects navigation, not an outstanding request, open editor document or the chat's tool scope. A changed workspace definition invalidates old connector scope checks.

## Concurrency and uncertain outcomes

The chat queue serializes browser delivery per bound conversation. Request state is durable before the send boundary; same-ID replay compares the immutable payload. The editor uses captured target/revision state. The approval layer rechecks ownership after human approval. These checks address different races and none substitutes for the others.

A distributed browser operation cannot honestly promise exactly-once external side effects when a crash occurs between a website action and local evidence. This application guarantees persistent ID deduplication and no automatic replay across uncertainty, not mathematically perfect exactly-once execution of an external website or shell command.

## Release boundary

Production trust extends beyond compiled Go code: browser version and profile permissions, OpenSSH configuration, target OS isolation, external tunnel binary, account connector permissions and update-signing practices all matter. They must be qualified together. A release artifact therefore reports `productionQualified:false` until the release gates are satisfied; there is no hidden configuration toggle that manufactures qualification.

## Workbench extensions in 1.1

`internal/taskboard` is a persistent task/receipt/verification/archive authority; it does not implement a second browser executor. The server routes task operations through the existing engine with parent and child grants. `internal/browser/frame.go` adds short-lived one-use screenshot input capabilities and an isolated-world DOM/geometry probe. The existing desktop broker is integrated behind administrator machine routes and generation-bound tickets; `internal/rfbclient` provides the new bounded Go decoder used by the WASM canvas.

The model's MCP discovery and invocation share the persisted surface predicate. Full mode remains the default. Readiness and inventory never substitute a browser connection for actual login or a configured SSH alias for remote identity. Frontend task receipts, main chat inputs and OS jobs keep independent lifecycles. See BROWSER-AND-TASKS.md, MACHINE-VIEW.md and MCP-SURFACES.md for their explicit contracts.
