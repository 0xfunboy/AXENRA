# Source provenance and distribution boundary

The exact implementation baseline is the uploaded Go 1.0 archive. The original desktop archive was inspected to establish the rendering/window architecture. Jelly was inspected as a behavioral reference under its supplied restrictive license; its code, documentation text and assets are not redistributed.

| Supplied archive | Bytes | SHA-256 |
|---|---:|---|
| `Svolo-Go-1.0.0-rc.1-complete.zip` | 46120173 | `892a45442311946a33e5ae873038d3be8def9fafe9b4f8405ba6b62714a5f77b` |
| `svolo-main.zip` | 9620864 | `e2eba375b4c4ea814fb5a5f78d0542621a074d8f0f69338601970cc140bdf7df` |
| `jelly-main(1).zip` | 19332915 | `380ee5f64c62f8288d8ade34ac61e5ed4bc0d37910632cf643f2134b2e059452` |

No live repository, user server, SSH configuration or ChatGPT account was modified. Source inputs are distinguished from the independently implemented work in DESIGN-REVIEW.md and the machine-readable `release/refactoring.json`.

## Implemented versus inherited

The Go 1.0 baseline already contained ordinary-chat browser control, SSH/import/remote pins, file revisions, jobs, project/ATP operations, browser assertions/artifacts and a protected desktop-broker package. AXENRA adds the durable taskboard, frame capability protocol, RFB Go client, live-view integration, compact MCP publication, migration aliases and redesigned Go/WASM frontend. Keeping these distinctions prevents inherited functionality from being presented as new work or a reference product's code from being implied as included.

The module and command identity are now AXENRA. Old product names remain only where needed for source provenance, unchanged legal terms, explicit migration/data/header compatibility and related tests. The visual identity, wordmark, icons and screenshots were replaced. No old marketing image is included as the new frontend.

## License and assets

`LICENSE.md` is byte-identical to the supplied Go project's 0xfunboy Non-Commercial License v1.1. Applicable inherited MIT notices and the official Go runtime license remain in `legal/`. Their presence does not make the complete application MIT-licensed or establish unrestricted commercial rights. No legal or trademark clearance is asserted.

No Jelly implementation, dependency, image, mark or font is in the archive. The official Go WebAssembly loader is the one belonging to the actual build compiler. HTML/CSS and narrow DOM/CDP expressions are documented browser-boundary assets; the application and UI logic remain Go. Chromium, OpenSSH, Git and cloudflared are operator-installed external tools, not bundled redistributions.

## Integrity and reproducibility

`release/refactoring.json` compares delivered files to the Go baseline, accounting for the renamed command directories. `release/validation/baseline-comparison.json` compares named test nodes after normalizing only the module prefix. `release/build.json` records targets/compiler and artifact hashes. The Linux binary smoke report describes an actually executed artifact; cross-compilation is not mislabelled as native execution.

`MANIFEST.sha256` covers delivered files except itself. The ZIP has a separate external checksum. These are local integrity records, not a publisher signature, an independent attestation or proof of production fitness. No cookies, browser profiles, private keys, user credentials or live server data are distributed.
