# Production qualification gates

## Current decision: blocked

This delivery is a release candidate with working components and local test evidence. It is not a certified production build, and it does not have full behavioral parity with every legacy capability. No user account, SSH fleet or public tunnel was used during validation. The binaries report `productionQualified:false`.

| Gate | Current evidence | Required before a production claim |
|---|---|---|
| Supported patched compiler | Built with available Go 1.23.2 | Rebuild UI/loader/all binaries with a supported patched Go release, rerun all checks and vulnerability review |
| Exact artifact reproducibility | Build and SHA-256 manifests included | Independent clean builder verifies source and artifact chain |
| Real ordinary ChatGPT | Native synthetic DOM fixtures pass | Actual account login, exact chat binding, upload, native approvals, current composer and response evidence |
| Real public MCP | Handler/scope/approval tests pass | HTTPS/DNS/account connector, read/edit/revocation, session recovery and denial-path tests |
| SSH deployment | Resolver/bootstrap mocked tests | One real enrolled server per claimed OS, host-key handling, agent auth, restart/reconnect and wrong-node denial |
| Desktop OS support | Six cross-builds; Linux binary smoke | Native Windows/macOS/Linux GUI and service acceptance, browser detection, permissions and signing |
| Dedicated machine surface | TCP/HTTP/WebSocket/RFB fixture and Go decoder tests | Real dedicated OS desktop, secure SSH topology, supported protocol, input layout/key state and browser WASM/WebSocket acceptance |
| New browser tasks | Durable registry, fault/lease/archive tests and native synthetic browser workflow | Live websites, approvals, concurrent user activity and resource-soak tests |
| Data durability | Local fault/concurrency tests | Soak tests, disk exhaustion, power-loss/storage semantics, backup and recovery rehearsals |
| Files/process isolation | CAS/path/scope tests | ACL/xattr/ownership expectations, malicious repository threat review, process cancellation on each OS |
| Supply-chain/signing | Local checksums, no publisher | Signing/notarization, maintained update feed or explicitly manual deployment procedure |
| Feature completeness | Matrix explicitly lists replacements | Product owner accepts differences or missing capabilities are implemented and qualified |
| Security assessment | Defensive tests and source review | Independent security review and deployment-specific account/network policy review |

## Toolchain limitation

The official Go download index was checked on 2026-10-16 and reported Go 1.27.2 as stable. The available build toolchain was Go 1.23.2. Fetching the current toolchain failed in the container because network/DNS access to the toolchain source was unavailable. The failure evidence is retained in `release/validation/toolchain-download.txt`. A minimum go.mod version is not an endorsement of shipping an old runtime.

Do not expose the included Go 1.23.2 demonstration binaries publicly as a production service. Use them for controlled evaluation only, then rebuild with the supported toolchain and requalify. Go's published support policy covers the latest two major releases; consult the official references rather than relying on a stale version printed in documentation.

## Acceptance scenario required on the target setup

Use a disposable root on the desktop and one SSH node. Establish ordinary ChatGPT login. Bind the exact conversation to the root. Enroll the public connector, read a known file and verify the expected instance. Approve a small edit, confirm contents/mode and deliberately produce a stale-revision conflict. Run a bounded harmless command and cancel another. Change explorer targets while a file is open and verify its save destination.

Then introduce expired login, browser close, tunnel interruption, remote daemon restart, changed SSH configuration, wrong host identity, changed root definition, approval timeout and controller crash immediately after browser dispatch. No scenario may silently send a second message, execute on a different node or grant itself consent. Record actual request/turn/job IDs without publishing credentials.

## Go-only boundary and missing parity

The application code and interface logic are Go. Browser runtime assets are documented boundary files. Native OS-wide accessibility, a full interactive terminal, rich editor language support, a dedicated VSIX, automatic provider-driven plan workers and automatic per-node commits are not implemented equivalents. They cannot be hidden by a passing compiler or a “production” label. The product owner's explicit requirements must be reconciled with this matrix before announcing full completion.

## Release decision procedure

Store sign-off evidence alongside the exact source/binary hashes. Update the feature matrix to match actual behavior. Keep adverse findings and failed/skipped tests visible. A release owner may approve a narrower deployment scope, such as one validated Linux desktop and one Linux node, but that does not qualify all six cross-built platforms. This repository contains no switch that can replace that decision process.
