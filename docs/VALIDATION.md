# Validation record

**AXENRA 1.1.0-rc.1 · 2026-10-16 · Production qualification: false.** All runs used disposable local data and explicitly labelled synthetic fixtures. No user ChatGPT account, SSH node, repository, public tunnel, browser profile or existing installation was used or modified.

The machine-readable record is [release/qualification.json](../release/qualification.json). The exact compiled targets and hashes are in [release/build.json](../release/build.json); hashes for all delivered files are in `MANIFEST.sha256`.

## Results and counting method

| Execution | Passing top-level tests | Passing named subtests | Failed nodes | Skipped nodes |
|---|---:|---:|---:|---:|
| Default Go suite | 177 | 253 | 0 | 8 |
| Race-detector suite | 177 | 253 | 0 | 8 |
| Explicit native browser/server invocation | 64 | 74 | 0 | 0 |
| **Unique default + native coverage** | **185** | **290** | **0** | **0** |

The unique combined result contains **475 passing test nodes**, not 475 independent top-level tests. The native invocation also reruns ordinary tests in its selected packages. Counts are deduplicated by package/test name; repeated executions and the race suite are not added to inflate coverage. All eight tests skipped by default were subsequently enabled and passed.

`go vet ./...`, Go/WASM-specific vet and Go formatting checks passed. The exact packaged Linux amd64 executable passed **30/30 smoke checks**. These results do not prove the absence of every concurrency, security or production compatibility defect.

### Preserved baseline coverage

The supplied Go 1.0.0-rc.1 baseline was independently run: 142 top-level tests and 211 named subtests passed; seven native tests were skipped. **All 360 observed baseline test nodes are present in the final default suite; none were removed.** There are 78 additional observed nodes in the default suite. Only the module/renamed command-package prefixes are normalized when comparing names.

All **131 baseline Go source files** are retained at corresponding paths, including the two command-directory renames. There are **18 additional Go files**, for **149** total. This is observed non-regression in covered behavior, not a guarantee for untested environments or a claim of parity with features already missing from Go 1.0.

Evidence: [baseline comparison](../release/validation/baseline-comparison.json), [source mapping and hashes](../release/refactoring.json), [baseline raw run](../release/validation/baseline-tests.jsonl).

## New boundary coverage

The added tests exercise task persistence, exact request replay, conflicting payloads, revision/generation mismatch, restart classification, receipts surviving archival, rejected proof not mutating stored state, parent scope and takeover, task namespace collisions, and stale or duplicated browser input capabilities. The MCP tests check that compact discovery and execution agree, including attempted direct-name/workspace-call bypasses.

Machine tests use real local TCP, HTTP and WebSocket transports with an explicitly synthetic RFB server. They decode actual framebuffer bytes, check read-only filtering, validate one-use ticket and Origin requirements, and reject input after revocation. The Go decoder also tests framing, supported encodings, resize and bounded inputs. This is **not** a claim that a real remote OS desktop or the browser-side RFB/WebSocket adapter has passed end-to-end qualification.

Compatibility tests cover prior Go private-directory detection, old/new instance headers and conflicting identity pins. Existing chat, SSH, files, jobs, project/plan, approval and public-listener tests remain.

## Actual Chromium and Go/WebAssembly

The explicitly enabled native tests are:

| Test | Purpose |
|---|---|
| `TestChromiumAcceptance` | Existing browser actions against local synthetic documents |
| `TestChromiumMultiTabObservation` | Observation/target separation across owned tabs |
| `TestChromiumAgedBackgroundObservation` | Existing aged/background observation behavior |
| `TestChromiumViewportAndPasswordFollowup` | Viewport and follow-up field boundary |
| `TestChromiumFrameCapabilitiesAndIsolatedProbe` | New isolated-world probe, geometry, replay and stale-capability rejection |
| `TestNativeBrowserChatBoundary` | Chat composer, Unicode and guarded delivery boundaries |
| `TestNativeNewComposerAndTerminalEvidence` | Contenteditable composer, native approval refusal and terminal-response evidence |
| `TestGoWASMControlRoomChromium` | Actual compiled frontend, authenticated backend, files, tasks and responsive layout |

The workbench test starts an authenticated disposable server and the actual Go/WASM frontend. It checks that changing explorer roots cannot redirect an already-open editor save; creates a queued task through the UI without launching it; explicitly opens its isolated browser; verifies its synthetic title; captures an artifact; and visits the machines/evidence panels. It checks the 390 × 844 responsive layout for document-level horizontal overflow. It does not establish complete accessibility or mobile usability.

### Fixture restrictions

The container Chromium policy blocks all URL navigation, including localhost. Native fixtures therefore install synthetic documents into `about:blank` through CDP. The Go/WASM test uses a **test-only fetch relay to the actual disposable HTTP server**, plus **test-only in-memory WebStorage** because the test page has an opaque origin. Neither adapter is present in the production frontend. This method does not establish Internet navigation, account login or live ChatGPT DOM compatibility.

The isolated container needs `AXENRA_TEST_NO_SANDBOX=1` for native tests. That explicit test-only setting is not the production default. Normal deployment must retain the browser sandbox.

The screenshots in [screenshots/](screenshots/README.md) are actual test captures, not generated mockups. The browser fixture is visibly labelled **LOCAL ACCEPTANCE FIXTURE / NOT A LIVE WEBSITE**. The chat panel contains a real empty delivery binding, not fabricated account messages. The Machines image shows passive inventory and a disconnected viewer, not a claimed remote desktop connection.

### Retained adverse findings

Initial native runs failed because three inherited tests had not honored the explicit container-only no-sandbox test setting. A subsequent native frame test exposed screenshot capture before Chromium had rasterized a resized viewport. The test harness now waits for a readable frame before proceeding, with a bounded read-only readiness loop; input is never automatically replayed and authorization checks were not weakened. A parent/child test fatal-reporting issue was corrected in the test helper.

The original failed logs remain as `native-initial-test-harness-findings.jsonl` and `native-compositor-readiness-findings.jsonl` under `release/validation/`. The final explicitly enabled suite passed after those corrections. Retained failure evidence is not represented as a passing execution.

## Packaged Linux executable

The smoke runner starts the **exact shipped Linux amd64 executable** with fresh private/workspace directories and real ephemeral loopback listeners. Its 30 checks cover admin authentication and identity, public MCP denial of administrative routes, workspace registration, read/save/conflict and mode preservation, chat registration without inference, bounded process jobs, passive machine inventory, queued task replay, stale revision refusal, non-loopback desktop refusal, full/compact surface selection, CLI discovery and graceful exit.

```sh
go run ./cmd/smoke --binary release/platforms/linux-amd64/axenra
```

[The smoke report](../release/validation/binary-smoke.json) records the tested executable's SHA-256, matching the build manifest. No real account or SSH connection is made by this smoke suite. Its result is **not** a qualification of the entire GUI/browser/MCP/desktop workflow.

Linux arm64, macOS amd64/arm64 and Windows amd64/arm64 were cross-compiled, not executed on their native systems. All distributed platform artifacts are unsigned evaluation builds. [Artifact formats](../release/validation/artifact-formats.txt).

## Build and compiler limitation

`go run ./cmd/release` built the Go/WASM module and matching official Go loader, ran default tests and vet, and compiled all six CGO-disabled binaries. The full test, race, native and vet checks were subsequently repeated against the final formatted source. There are 66 generated tool definitions and 25 principal English manuals.

The available compiler was **Go 1.23.2**. The official download index reported Go 1.27.2 when checked on 2026-10-16. Fetching the updated toolchain failed on the environment's DNS/network path. [Failure evidence](../release/validation/toolchain-download.txt) and [official references](REFERENCES.md) are retained. **A supported patched compiler rebuild and requalification are prerequisites for production exposure.** A minimum version in `go.mod` is not a production compiler recommendation.

The repository has no third-party Go module dependency. Browser assets still include HTML/CSS, the official Go WASM loader, a tiny loader bootstrap and narrow DOM/CDP expressions. This is Go application/UI logic, not a claim that a browser runtime contains no scripting boundary. No font files, user credentials, Jelly source/assets or legacy Node/Electron runtime tree are bundled.

## Raw evidence and reproducibility

All paths below are relative to the repository root:

| Evidence | Path |
|---|---|
| Default tests and exit | `release/validation/unit-tests.jsonl`, `.exit` |
| Race tests and exit | `release/validation/race-tests.jsonl`, `.exit` |
| Explicit native tests and exit | `release/validation/native-tests.jsonl`, `.exit` |
| Vet, WASM vet and exits | `release/validation/vet.txt`, `wasm-vet.txt` and matching `.exit` files |
| Build command output | `release/validation/release-build.txt`, `.exit` |
| Exact binary smoke | `release/validation/binary-smoke.json`, `.txt`, `.exit` |
| Baseline preservation | `release/validation/baseline-comparison.json` and baseline raw run |
| Source mapping | `release/refactoring.json` |
| Final qualification summary | `release/qualification.json` |

The [production gates](PRODUCTION-GATES.md) still require real ChatGPT login/enrollment, public HTTPS MCP, the target SSH topology, real dedicated desktop and OS-specific GUI/service behavior, storage/soak/security review, and signing. Tests establish covered behavior; they cannot turn those missing validations into a production certification.
