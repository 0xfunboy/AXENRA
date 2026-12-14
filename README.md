<p align="left"><img src="brand/mark.svg" width="54" alt="AXENRA mark"></p>

# AXENRA
### Your conversation. Your machines. Your control.

**AXENRA is a Go workbench for the ordinary ChatGPT website, isolated browser tasks and explicitly authorized local or SSH workspaces.** One executable serves the interface, runs the controller, manages tools and exposes the CLI. The interactive frontend is written in Go and compiled to WebAssembly.

Version 1.1 adds a browser task workbench, guarded screenshot input, a dedicated machine viewer and a new visual identity.

**What happens if a task is interrupted?** AXENRA records the operation before acting. If the browser submits a form and the connection drops before a response arrives, the task keeps the uncertain outcome for review. Restarting the controller won’t submit the form a second time. A task passes verification only when every required check has fresh evidence. See the [task registry](internal/taskboard/store.go) and [recovery tests](internal/taskboard/store_test.go).

> **Release: 1.1.0-rc.1. Evaluation build, not production-qualified.** Source, six cross-platform binaries, tests and evidence are included. Real ChatGPT account/MCP enrollment, deployment on your SSH servers, native Windows/macOS execution and an independent security review remain release gates. The included artifacts were built with Go 1.23.2 because an updated toolchain could not be fetched in this environment. Rebuild with a supported patched compiler before production deployment. [Qualification](docs/PRODUCTION-GATES.md) · [Validation](docs/VALIDATION.md)

![Actual AXENRA Go/WASM interface and a local browser acceptance fixture](docs/screenshots/browser.png)

*The running Go/WASM interface and a Chromium task captured in an automated local test. The sample page uses synthetic data.*

## One model path, without substitutes

AXENRA opens **the authentic ChatGPT website** in a dedicated persistent Chromium profile. You sign in there, bind an exact ordinary conversation and authorize its MCP tools separately. There is no inference API, alternative provider, Codex runtime, Work integration, Workspace Agents backend or automatic fallback model.

The local HTTP API controls this application; it is not an inference API. An AXENRA workspace is an authorized directory, not an OpenAI hosted agent. The chat panel is a delivery journal and an optional view of the actual website, not an invented provider-based conversation.

## What the product does

| Surface | Implemented behavior |
|---|---|
| **ChatGPT** | Exact conversation bindings, account profiles, readiness, native login window, attachments, persistent request IDs, guarded admission, delivered/uncertain/terminal states, pause/resume and exact-turn stop |
| **Browser** | Owned tabs, navigation/history, passive observation without retargeting tools, explicit target selection, viewport presets, fit/zoom, sampled frames, short-lived one-use manual-input capabilities and saved artifacts |
| **Tasks** | Separate browser profiles, persistent definitions and receipts, revision/generation checks, explicit URL/title/text/visibility/image/artifact assertions, interrupted recovery, archive retention and parent-workspace authority |
| **Machines** | Passive controller/SSH inventory; opt-in dedicated loopback RFB desktop, real framebuffer rendering, read-only default, separately authorized human input and revocation of connected viewers |
| **Files** | Local/remote folder browser, text editor, captured save destination, revision conflicts, ordinary permission preservation, compare/find, rename and directory creation |
| **SSH** | Reviewed OpenSSH/VS Code configuration discovery, alternate client/config paths, multiple identities and certificates, host-key verification, explicit bootstrap, remote instance and root-definition pins |
| **Commands & projects** | Explicit bounded process jobs, output and cancellation, Git/board/issues operations and native Go ATP plan handling; plans go to the same ordinary chat |
| **Evidence** | Screenshot/download records, SHA-256-verified artifact retrieval, task verification history, delivery receipts and event-gap signals |
| **Control** | Human takeover, per-action approvals, loopback administration, scoped trigger credentials, tools-only public MCP, full/compact discovery-and-dispatch consistency |
| **Integration** | Identity-pinned CLI and SSH controller profiles, cold-start `wake`, prompt-free `ensure`, six generated VS Code process tasks and reviewed optional tunnel supervision |

See [feature coverage](docs/FEATURE-MATRIX.md) for inherited behavior, new work and features deliberately not claimed. A dedicated RFB viewer is **not** OS-wide model computer use, an automatic desktop installer, a container sandbox or a full terminal. Browser tasks and browser tabs are separate concepts.

## Start locally

Use an updated Chromium-family browser and OpenSSH already installed by you. Chat authentication requires a usable graphical session. Git and cloudflared are needed only for their respective optional paths. There is no Node, Electron, npm or Python runtime requirement.

**Windows amd64, PowerShell from the extracted directory:**

```powershell
.\release\platforms\windows-amd64\axenra.exe doctor
.\release\platforms\windows-amd64\axenra.exe start
```

**Linux amd64:**

```sh
chmod +x release/platforms/linux-amd64/axenra
./release/platforms/linux-amd64/axenra doctor
./release/platforms/linux-amd64/axenra start
```

On macOS select `darwin-arm64` for Apple silicon or `darwin-amd64` for Intel. Windows/macOS artifacts are unsigned, cross-compiled and not runtime-qualified; do not bypass local security policy to execute them.

Register a disposable workspace, create or bind a conversation, choose **Open ChatGPT / login**, then **Prepare chat**. Add the tools-only HTTPS MCP connector in ChatGPT separately before asking it to use files or browsers. Starting a browser does not prove login, connector permission or task success.

The app-mode controller window uses an external installed Chromium runtime. ChatGPT can be focused in its own native window, or observed through the workbench. This is **not an embedded Electron WebContentsView**. See [browser engine and topology](docs/BROWSER-AND-TASKS.md).

New installations use the user configuration directory under `axenra`. An existing **Svolo-Go 1.0** private directory is detected and reused in place unless an explicit data path or existing AXENRA directory takes precedence. This prevents a rebrand from silently creating a second empty controller. **Stop the old process and supervisor first.** Original Electron application data is a different format and must not be pointed at this binary. [Migration](docs/MIGRATION.md)

## Try an isolated browser task

Choose a workspace, select **Tasks → New task**, enter a starting URL and one explicit check, then create the task. Creation persists a definition without opening a browser or sending a prompt. Choose **Open isolated task** to start its dedicated profile; observe its actual page in Browser. Save evidence and use **Verify checks** to record what was verified and when.

**Take back control** pauses the selected conversation and revokes browser/desktop authority for the selected workspace and its tasks. It does not undo completed website actions or kill unrelated OS jobs. After a timeout use **Recover dispatch**, preserving the original ID; do not generate a new task action blindly.

The optional Machines viewer requires a dedicated RFB 3.7/3.8 endpoint already bound to literal loopback, optionally reached through your own SSH forward. It connects only on an explicit click. Start with **View only**. [Machine setup and limits](docs/MACHINE-VIEW.md)

## Build everything with Go

```sh
go run ./cmd/release
```

This builds Go/WASM, copies the matching official Go runtime loader, runs tests and vet, builds six CGO-disabled binaries and emits schemas and checksums. Use `-targets=linux/amd64` to restrict the build. A language minimum in `go.mod` is not a production compiler recommendation.

The source has no third-party Go module dependencies. HTML/CSS, Go's `wasm_exec.js`, a small bootstrap and narrow DOM/CDP boundary expressions remain necessary browser assets. Application state and UI behavior are Go, not a second JavaScript application.

## Documentation map

[Start here](docs/GETTING-STARTED.md) · [Operating paths](docs/OPERATING-PATHS.md) · [Browser & tasks](docs/BROWSER-AND-TASKS.md) · [Machines](docs/MACHINE-VIEW.md) · [Reliability](docs/RELIABILITY.md) · [Chat](docs/CHAT.md) · [SSH](docs/SSH.md) · [Files & commands](docs/FILES-AND-JOBS.md) · [CLI](docs/CLI.md) · [VS Code](docs/VSCODE.md) · [MCP surfaces](docs/MCP-SURFACES.md) · [Tunnels](docs/MCP-AND-TUNNELS.md) · [API](docs/API.md) · [Plans](docs/PLANS-AND-PROJECTS.md).

For maintainers: [Architecture](docs/ARCHITECTURE.md), [Development](docs/DEVELOPMENT.md), [Security](docs/SECURITY.md), [Migration](docs/MIGRATION.md), [Feature matrix](docs/FEATURE-MATRIX.md), [Validation](docs/VALIDATION.md), [Production gates](docs/PRODUCTION-GATES.md), [Design review](docs/DESIGN-REVIEW.md), [Brand guide](docs/BRANDING.md) and [Provenance](docs/PROVENANCE.md). Exact tools and routes are in `schemas/`.

## License and distribution

The supplied **0xfunboy Non-Commercial License v1.1** is preserved unchanged in [LICENSE.md](LICENSE.md). Applicable incorporated-material and Go runtime notices remain in [legal/](legal/NOTICE.md). The supplied Jelly source and assets are **not bundled or translated into this release**; reviewed product behaviors were implemented in the existing Go authority model. See the documented design/provenance boundary.

AXENRA is a proposed product identity, not a trademark or domain-availability clearance. No affiliation with OpenAI, Google, Microsoft, Cloudflare or reference-product authors is asserted. No user keys, cookies, profiles or server data are included.
