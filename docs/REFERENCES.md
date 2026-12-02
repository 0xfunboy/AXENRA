# External technical references

These references explain external technology boundaries, not evidence that the current account or deployment was qualified. Source archives and hashes are in PROVENANCE.md. Product behavior is documented from this repository and its tests.

- Electron introduction and embedded Chromium: https://www.electronjs.org/docs/latest/
- Electron WebContentsView: https://www.electronjs.org/docs/latest/api/web-contents-view
- Go release support policy: https://go.dev/doc/devel/release
- Official Go download metadata: https://go.dev/dl/?mode=json
- Go WebAssembly: https://go.dev/wiki/WebAssembly
- Chromium DevTools Protocol: https://chromedevtools.github.io/devtools-protocol/
- RFB protocol specification, RFC 6143: https://www.rfc-editor.org/rfc/rfc6143
- OpenSSH configuration: https://man.openbsd.org/ssh_config
- VS Code Remote-SSH: https://code.visualstudio.com/docs/remote/ssh

The official Go metadata was checked on 2026-10-16 and listed Go 1.27.2. The actual build environment only provided Go 1.23.2; its failed toolchain download and the release gate remain explicit. Consult current upstream support/security information before rebuilding or deploying.
