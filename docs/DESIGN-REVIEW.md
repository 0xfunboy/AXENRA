# Reference-product review and implementation decisions

## What was reviewed

The supplied Jelly archive was reviewed as a reference for useful product behavior around browser tasks, reliability, machine surfaces and MCP ergonomics. Its LICENSE is a proprietary personal-use license rather than an unrestricted open-source grant. This release therefore does **not** vendor Jelly, port its implementation line by line, reproduce its frontend/assets, or describe its license as covering commercial redistribution.

The changes were implemented in the delivered Go project's own storage, browser, authorization and UI structure. Some building blocks already existed in that Go base. The review is not an assertion that task registries, RFB, checks or compact tool schemas are proprietary inventions; it records why these behaviors were selected for this product. Legal distribution rights require their own review.

## Selected capabilities and concrete implementation

| Useful behavior | Existing Go base | AXENRA work | Where |
|---|---|---|---|
| Bounded task browser contexts | Managed profiles and browser tools | Durable task records, independent task profiles, parent authorization, receipts, verification history and archival | `internal/taskboard`, `internal/server/tasks.go` |
| Evidence-based completion | Assertions, artifact records/hash verification and request ledger | Explicit configured task checks, current-generation proof validation, failed/unknown states rather than optimistic success | taskboard and task action router |
| Human intervention without stale continuation | Browser control epochs and approvals | Parent-to-child takeover, invalidated task evidence/leases and desktop-generation revocation | `internal/server/machines.go`, taskboard, machine routes |
| Observe a page without retargeting actions | Multi-tab observation and viewport paths | Workbench target separation, scoped one-use frame capabilities, isolated-world mutation/geometry probe, CSS-coordinate input | `internal/browser/frame.go`, Go/WASM workbench |
| A genuine machine view distinct from browser screenshots | Dormant protected desktop broker/WebSocket transport | Reviewed endpoint inventory/bindings, cookie+Origin protected route, Go RFB decoder, real canvas UI, read-only default and live revocation | `internal/desktopview`, `internal/rfbclient`, machine server/UI |
| Compact model tool vocabulary | Generic operation wrapper and base catalog | Persisted full/compact mode, list/call symmetry and session invalidation on changes | `internal/server/exposure.go` |
| Lower-cost observation and explicit failure | Bounded screenshot/data paths, journal cursors | Visibility-aware polling, frame request backpressure, bounded RFB queues, receipts/recovery and passive machine inventory | browser/frame, RFB client, Go/WASM |
| Discoverable operator workflow | Generic control-room functionality | New workbench layout, task forms/cards/archive, machine pane, evidence library, original AXENRA brand assets | `cmd/axenra-ui`, `internal/server/web`, `brand` |

The reference's reliability and MCP guide areas informed the behavioral review. Exact high-level reference paths are `docs/guides/RELIABILITY.md` and `docs/reference/MCP.md` within the supplied archive. They are not redistributed here.

## Deliberately not imported or claimed

No Jelly runtime, TypeScript/Node application, vendor browser distribution, proprietary asset, dependency tree or alternative model provider is included. No remote arbitrary-CDP attachment, automatic VM/container provisioning, OS-wide agent accessibility/desktop-input stack, CEF native embedding, compressed full-motion stream, full terminal, or autonomous provider scheduler was added. The dedicated machine viewer is user-controlled and does not become a model tool merely because the UI shows pixels.

Network diagnostics, downloads, deterministic workflows, assertions, project tools and artifact verification already present in the Go base were preserved rather than renamed as newly invented capabilities. The complete base-tool catalog remains generated from actual source. The new `task-action` and `task-status` tools are additional orchestration around the existing engine, not a second tool executor with weaker permissions.

## Browser-engine finding

The uploaded original Svolo `desktop/package.json` declares Electron 44.5.1. Its browser manager and main process use `WebContentsView`, so Chromium was embedded within Electron. The prior Go release instead launched an installed Chromium runtime. The user's observation about the different window experience was therefore meaningful: same rendering-engine family, different integration and window lifecycle. AXENRA does not falsely call its screenshot pane a native WebContentsView.

## Preservation strategy

The delivered Svolo-Go 1.0.0-rc.1 archive was the implementation baseline, not a fresh rewrite of functioning file/SSH/chat services. Full MCP is the default. Existing route names and core tool behaviors remain. Legacy instance/header and data-path compatibility are tested. All baseline test-node names are compared with the final suite rather than deleting tests to make the count look positive. New negative tests cover scope confusion, archive receipts, old input capabilities, caller-supplied parent IDs, compact-mode bypass and read-only desktop attacks.

This establishes observed non-regression in covered cases, not a universal promise for all account, browser, OS and deployment combinations. Real login, public MCP, SSH fleet and actual dedicated-desktop qualification remain explicit gates.
