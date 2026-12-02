# Getting started

## Choose the controller, not merely a server

The controller is the computer that owns the real ChatGPT browser profile. A remote tools node only needs the Go daemon, an SSH connection and explicitly authorized folders. Installing a headless tools daemon on a GPU server does not give that server an authenticated desktop ChatGPT session.

The normal supported design is one personal controller, several trusted SSH nodes and an ordinary conversation bound to a selected set of roots. Treat all application data as sensitive, including the message ledger and screenshots. Use a dedicated unprivileged OS account when evaluating execution features.

## Before launching

Install your chosen supported Chromium-family browser, OpenSSH and optionally Git. Use `axenra doctor` to inspect what the binary detects. A missing GUI, browser or SSH executable must be resolved before the corresponding path is used; the command does not install anything. A named cloudflared tunnel is optional and is configured separately with an existing account/tunnel. No ChatGPT API key is requested.

The included builds are release candidates. Read the production gates before using real credentials or exposing a tools endpoint. Native Linux GUI behavior still needs evaluation on the actual desktop even though the binary/fixture tests pass in the build environment.

## Explicit foreground configuration

From the repository root, a Linux example is:

```sh
./release/platforms/linux-amd64/axenra serve \
  --data "$HOME/.config/axenra" \
  --listen 127.0.0.1:7331 \
  --mcp-listen 127.0.0.1:7332 \
  --artifacts-dir "$PWD/release/platforms"
```

Open the existing controller from another terminal:

```sh
./release/platforms/linux-amd64/axenra ui --data "$HOME/.config/axenra"
```

Alternatively `start` launches the daemon and then the application window, writing a private launcher log. `start --no-ui` starts it without opening the control room. `start --chromium /absolute/path/to/chromium` supplies an explicit browser. `serve --artifacts-dir` is useful when binaries are deployed outside the release tree; otherwise SSH bootstrap can find sibling platform directories in this delivery.

A fresh `start` uses default ports. For multiple controllers use distinct data directories and foreground `serve` with explicit different ports. Port `:0` is supported for ephemeral test/development listeners, but an external reverse proxy then needs the actual published address. The CLI discovers it from private service metadata, rather than assuming port 7331 is always correct.

## First useful conversation

Register a folder you own using the Workspaces control. Do not register your home directory, SSH directory, root filesystem or AXENRA's private data directory. Leave execution disabled initially. A folder registration does not copy or upload all its files.

Create a new chat or supply an exact existing conversation URL. Choose a descriptive name and verify the selected workspace. Click **Open ChatGPT / login** and complete authentication on the real website, including any account verification. The profile persists; no password is captured by AXENRA. Choose **Prepare chat** and inspect browser, login and composer readiness separately from connector readiness.

Send an ordinary low-risk prompt first. The controller persists an ID before it attempts browser delivery. Inspect the request state; HTTP acceptance is not evidence of a completed response. A login challenge or manual draft should stop automation rather than overwrite user activity.

## First tool call

A browser conversation alone cannot reach your workspace. Review MCP publishing, mint a connector restricted to that chat's allowed sessions, add it through the account's ordinary ChatGPT connector flow and explicitly enable it. Validate a harmless read of a known test file. Then perform an approved edit on a disposable copy, verifying the revision and actual content afterwards.

The application deliberately does not automate the account's connector-consent UI, approve native ChatGPT approval surfaces or claim account eligibility. No inference fallback is used when the account cannot enable a connector.

## Add a remote machine

Open SSH Import, inspect detected OpenSSH/VS Code configuration files and review the aliases before applying. Unlock the separate credential vault before remote provisioning. Choose Detect/Install only after inspecting the target and binary source. Never replace an existing remote daemon without the explicit replacement decision. Connect, verify the remote identity, register a root on that node and bind the resulting local alias to your chat.

An imported alias is not the same as a connected server. A connected SSH process is not the same as a usable authenticated remote daemon. A healthy daemon is not proof that a particular folder is accessible. The UI and API keep these states separate.

## Stop and restart

Use `axenra service status --data DIR` to inspect the daemon. Use `axenra service stop --data DIR` for the explicit stop operation, or stop a foreground `serve` normally. Closing the browser control-room window alone is not a guarantee that the daemon has stopped.

On restart, request IDs and chat bindings are retained. Requests interrupted across delivery are not replayed; ambiguous states require reconciliation. Browser login may have expired independently. Re-entering credentials or consenting to a changed SSH configuration is intentionally a user action.

## Existing Go installations and new workbench panels

Before upgrading the delivered Go 1.0 release, stop its daemon and supervisor and take an offline private-state backup. Default discovery reuses an existing `svolo-go` store in place when no AXENRA store exists; use an explicit data path during first verification. This behavior does not convert an original Electron store. See MIGRATION.md before switching services or UI origins.

The new default central pane is Browser. Tasks creates isolated browser contexts without opening them until requested. Machines shows real passive inventory and an optional operator-provided dedicated RFB desktop. Evidence retrieves saved artifacts with hash verification. Neither an empty pane nor inventory refresh starts a browser, SSH connection or desktop installer. Login and approvals remain explicit user actions.
