# Development and release maintenance

## Commands

Use a supported, patched Go toolchain. The language minimum in go.mod is not a security-support policy. There are no third-party module downloads required by the application, but Go may still attempt a toolchain download if configured to do so.

```sh
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
go run ./cmd/release
go run ./cmd/smoke --binary release/platforms/linux-amd64/axenra
```

`cmd/release` builds the UI before the executable embeds it. Editing the Go UI without rebuilding `ui.wasm` would leave stale embedded assets, so use the release command rather than only building `cmd/axenra` after UI changes. The official wasm_exec.js must come from the same Go toolchain. The release command copies it automatically and generates build/checksum/tool/route metadata.

Targets are selected with `-targets=linux/amd64,windows/amd64`; `-verify=false` skips the test/vet stage only when it has separately been executed and recorded. It does not confer qualification. Binaries use CGO disabled, trimpath and stripped debug symbols. Code signing and platform installer creation are not implemented by this command.

## Native browser fixtures

The deterministic suite skips tests requiring Chromium. A targeted fixture run is:

```sh
AXENRA_E2E=1 go test -count=1 -v ./internal/chat ./internal/server \
  -run 'TestNativeBrowserChatBoundary|TestNativeNewComposerAndTerminalEvidence|TestGoWASMControlRoomChromium'
```

In the packaged build environment the isolated container additionally required `AXENRA_TEST_NO_SANDBOX=1`; do not copy that into a real desktop launch. The fixture uses synthetic documents and no real credentials. Browser policy in that environment blocked navigation, so documents were installed into about:blank through CDP. The UI fixture relayed fetch calls to a real disposable HTTP server through a test-only adapter. That relay is not compiled into the production UI runtime.

Native fixtures validate real Chromium input/events, Go/WASM behavior and guarded observation. They are not equivalent to logging into ChatGPT and calling a public connector. Original full-site Chromium tests are separately gated and remain unexecuted here.

## Adding a tool

Add the schema and implementation to the Go catalog/router, classify its mutation behavior and test authorization before and after approval. Ensure root, target and credential scope are carried through any remote route. Add an explicit test for human takeover between approval request and execution. Do not let a wrapper choose a fresh arbitrary host or reach the private ChatGPT browser.

Keep tool results bounded and treat every returned page/repository string as untrusted. Adding a new external MCP server requires explicit administrator configuration; it must not introduce an inference/sampling backend.

## Modifying the chat adapter

Change the narrow browser boundary in `internal/chat/dom_adapter.go` and test both composer generations. Required regressions include human draft preservation, busy conversation, challenge/login detection, native approval detection, upload errors, same-ID replay, missing terminal evidence and wrong-turn stop. Do not broaden a page-state projection to include credentials or private analysis because one selector stopped working.

Receipt, response and task outcomes are separate. Any change that marks inactivity as completion or turns a timeout into a new request ID violates the core admission contract.

## Storage migrations

Persisted changes need versioning and a documented recovery path. Never erase a ledger to make a startup test pass. Corrupt state should produce an explicit error rather than a silently empty history. Retention changes must preserve duplicate suppression or require an explicit, informed operator reset. Test crashes on both sides of every external side-effect boundary.

## Review and release evidence

Keep source checksums, build hashes, compiler/browser versions and raw test output with each release. Run binary smoke tests on the exact built artifact, not only `go test` source. Cross-compiling a Windows executable on Linux proves compilation, not Windows runtime behavior. Test real account login, native security prompts, file metadata, service lifecycle and network recovery on each claimed supported platform.

The release flag is intentionally false until those gates are satisfied. Do not change it merely to make a README appear production-ready.

## Workbench-specific acceptance

Build the UI before running its native test: `GOOS=js GOARCH=wasm go build -o internal/server/web/ui.wasm ./cmd/axenra-ui`. Use `GOOS=js GOARCH=wasm go vet ./cmd/axenra-ui` in addition to native vet, because build constraints exclude the WASM implementation from an ordinary native vet invocation.

`AXENRA_EVIDENCE_DIR=/absolute/output` makes the native Go/WASM acceptance test capture actual Browser, Tasks, Files, Machines, Evidence and mobile screenshots. It uses explicit synthetic pages and test-only transport/storage adapters where the environment prohibits navigation or opaque-origin storage. Do not ship those adapters in product handlers or claim the images show production accounts. `AXENRA_TEST_NO_SANDBOX=1` is a test-only opt-in for an isolated root container, not a recommended deployment flag.

The pure-Go machine route test uses actual TCP/HTTP/WebSocket framing and a deterministic RFB fixture. Extend it with live-platform acceptance rather than declaring a generated framebuffer to be a real OS desktop. New task receipts and archived IDs must never be garbage-collected to make tests pass.
