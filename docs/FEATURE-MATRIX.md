# Feature matrix: preserved, extended and not claimed

The comparison baseline for this release is the delivered **Go 1.0.0-rc.1** repository. "Preserved" means the route/code path and its covered tests remain, not that every production environment is certified. See VALIDATION.md for exact evidence and PRODUCTION-GATES.md for untested deployment conditions.

| Capability | 1.1 status | Exact boundary |
|---|---|---|
| Single Go module/executable and Go/WASM UI | Preserved | No Node/Electron/Python application runtime; documented browser assets remain |
| Ordinary ChatGPT as sole model path | Preserved | No inference API, Codex, Work, hosted agent or provider fallback |
| Chat bindings, account profiles, attachments and login window | Preserved | Actual account/site upload and connector eligibility unqualified |
| Durable input ID, same-payload replay and uncertain recovery | Preserved | No guarantee of transactional exactly-once external website effects |
| Exact-turn stop and pause/resume | Preserved | Distinct from shell cancellation or rollback |
| Managed Chromium and semantic browser tools | Preserved | Installed external runtime, not native embedded Electron/CEF |
| Passive multi-tab observation and viewport configuration | Preserved/extended UI | Viewing a tab does not silently select the tool target |
| Guarded screenshot input | New | Expiring one-use ID, session/tab/epoch/DOM/geometry check, isolated-world probe |
| Browser task registry | New | Separate profile, explicit parent, revision/generation, durable operation receipts |
| Task verification | New orchestration | Existing assertions plus current evidence, failed-check states and last sixteen histories |
| Task restart/archive recovery | New | Interrupted classification, reserved archived IDs and receipts; no automatic resume |
| Dedicated machine inventory/viewer | New integration | Existing broker extended; new Go RFB decoder and UI, opt-in user control |
| Read-only desktop enforcement | New integration/tested | Filtered server-side, separate expiring human grant and live revocation |
| Desktop installation/containers/VMs | Not implemented | Operator supplies dedicated secure loopback RFB endpoint |
| Agent OS-wide computer use | Still unavailable | User RFB viewer does not enable the model to drive the desktop |
| Full/compact MCP surface | New | Full compatibility default, identical discovery/call filtering; connector reinitialization required |
| File explorer/text editor/revisions/compare | Preserved | No rich IDE/LSP/Monaco parity; no silent wrong-root save |
| SSH import, identities/certificates, known hosts and bootstrap | Preserved | Keys referenced, not copied; real fleet deployment unqualified |
| Remote daemon/root-definition pins and chat allowlists | Preserved/compatibility hardened | Both old/new identity headers checked, no explorer retargeting |
| Process jobs/output/cancellation | Preserved | Not a full PTY or terminal emulator |
| Git/board/issues/Go ATP graphs | Preserved | No provider scheduler, automatic per-node commit or autonomous business-success claim |
| CLI, SSH control profiles, wake/ensure | Preserved | Controller must be reachable and have a usable GUI/login for chat |
| VS Code integration | Preserved | Six process tasks, not a dedicated VSIX extension |
| Trigger credentials, approvals, public MCP isolation | Preserved | Private single-owner control plane, not public multitenancy |
| Artifact registry/download and SHA-256 checks | Preserved/new evidence UI | Integrity of bytes, not proof of truth of external content |
| New identity/assets/frontend/docs | New | Original AXENRA assets; historical compatibility/legal references retained |
| Existing Go private state | Compatibility added | Reused in place after explicit old-daemon shutdown; not an Electron data converter |
| Six platform binaries | Cross-built | Packaged Linux amd64 smoke tested; other native platforms unqualified/unsigned |
| Production certification | Not established | Supported compiler rebuild, real account/network/native/desktop tests and independent review required |

## Selected reference ideas, not copied implementation

DESIGN-REVIEW.md maps useful task/browser/machine/reliability behaviors to new and existing Go packages. Jelly source/assets are not shipped. A pre-existing broker or assertion tool is identified as inherited rather than marketed as entirely new. No reference product's broader feature list is automatically a promise for this release.

## What a passing suite establishes

The final suite retains every baseline named test node after normalizing only the Go module and renamed command-package prefixes. It adds negative tests for the new boundaries and exercises actual Chromium with labelled synthetic pages. These facts support **no regression observed in the tested coverage**. They do not prove that no regression is possible in an untested OS, browser version, live account, SSH topology, storage device or third-party desktop server.
