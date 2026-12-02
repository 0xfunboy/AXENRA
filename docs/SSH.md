# SSH onboarding and remote workspaces

## Reuse OpenSSH, not VS Code internals

The application delegates actual SSH semantics to the installed OpenSSH executable. Import discovers the normal `.ssh/config` and eligible VS Code, VS Code Insiders and VSCodium user-settings profiles. It can identify a custom `remote.SSH.configFile` and SSH binary without installing a VS Code extension or reading VS Code Server's internal state.

`IdentityFile`, `CertificateFile`, `known_hosts` and an SSH agent have different roles. AXENRA records trusted configuration references and resolved metadata, not copies of private keys. An OpenSSH certificate is not a password and does not replace its associated key. Unlock encrypted keys through your normal agent workflow before noninteractive application connections.

## Review before evaluation

The import preview statically traverses the supported configuration/Include graph, lists concrete aliases and computes a digest. It does not run `ssh -G` during untrusted preview. Apply requires the same digest and an explicit alias selection. Changed input means review again, not an automatic configuration update.

The native OpenSSH resolver remains authoritative after trust. `Match exec` can run a local command even during effective-configuration evaluation, so a config file is executable policy, not inert data. Review it and the chosen SSH executable accordingly. Includes with dynamic token/environment/command expansion are refused by the integrity-pinned importer; simplify them to reviewable static paths or do not use that import path. Wildcard templates are not manufactured into arbitrary host inventories.

Multiple IdentityFile and CertificateFile entries are preserved by the new effective-config representation. Legacy simple resolver compatibility paths are not the onboarding authority. Repeated certificate or identity metadata is not flattened into one misleading “VS Code certificate.”

## Connection policy

Connections use strict host-key checking, batch mode and disabled agent forwarding. There is no hidden `StrictHostKeyChecking=no`, auto-add-known-host or password-prompt loop. Establish/verify the host's identity through your normal trusted OpenSSH process first. A changed host key is an incident to investigate, not a setup obstacle to suppress.

An imported host stores the exact config path, digest and optional SSH binary. Connect/bootstrap rechecks the reviewed configuration. If files changed since approval, the connection is blocked until another explicit review. Endpoint readiness requires an authenticated compatible daemon response, not merely a TCP listener or SSH PID.

Reconnect is enabled only through the host's explicit policy and established connection lifecycle. Manual disconnect invalidates the pending reconnect generation. It must not be undone by an old retry. Restarting the whole controller does not invent new authentication or unlock a protected credential vault.

## Remote deployment

Remote bootstrap is a separate administrator action. It detects the target platform, locates a supplied platform artifact and transfers the intended binary with hash verification. The bootstrap prefers `axenra` and supports the legacy filename only as a deployment-compatibility fallback. No old provider runtime is installed.

Keep `release/platforms` together with the controller binary, or set `serve --artifacts-dir /absolute/release/platforms`. The shipped artifact set contains Linux/macOS/Windows on amd64/arm64, but compilation is not deployment testing. Target shell, SSH server policy, service manager and execution permissions must still be qualified.

Before provisioning, unlock AXENRA's credential vault using its explicit control. Remote daemon tokens are stored in the protected vault and referenced by name; they are not appended to workspace configuration. Existing services are preserved unless replacement is explicitly requested. User-service mode and process mode are separate choices. The remote tool service uses an ephemeral secondary MCP listener to avoid unnecessary port conflicts; its SSH-forwarded admin service is the enrolled endpoint, not a public listener.

## Enrolling a folder

A remote root must first be registered on the remote daemon under its own session ID. The local controller then creates a reference containing the host ID, remote session ID and expected daemon identity. Enrollment resolves the remote workspace definition and pins it. The local reference has no local filesystem root.

Files, jobs, Git and project calls are forwarded with the expected instance and workspace-definition headers. If a remote administrator changes the registered root, old references fail instead of following the new directory silently. A matching display name alone is never proof of identity.

Execution is an additional permission. File access does not imply shell access. A shell command with a working directory is not a sandbox: use OS-level isolation and a dedicated account for hostile or untrusted code.

## Return path from a server to the chat

Desktop-to-server SSH does not grant server-to-desktop reachability. For command initiation on a remote node, configure one of these explicit designs: an SSH alias back to the desktop controller with pinned CLI/data/identity; or a loopback-only forwarded port with a scoped trigger grant and a separately authorized way to start the controller. Never bind the admin API to `0.0.0.0` as a workaround.

A direct SSH controller profile runs the fixed `control-rpc` operation and passes JSON on stdin. Its effective authority is that of the remote OS account owning the controller. For a less-trusted automation caller, prefer a scoped trigger credential over a narrowly controlled forward rather than giving it a general shell on the controller account.

## Troubleshooting by state

| State | Correct next action |
|---|---|
| Alias detected only | Review config, choose alias and apply import |
| Digest changed | Inspect all changed configuration/Include files and explicitly reapprove |
| Host key unknown/changed | Verify with a trusted administrator and your normal SSH client |
| Batch authentication fails | Load/unlock the intended key in the SSH agent and check resolved identities |
| SSH connected, daemon unavailable | Check selected remote port, process/service status and remote token |
| Identity mismatch | Stop work and re-enroll only after confirming the actual node |
| Root-definition mismatch | Review the new remote registration; do not edit the pin by guesswork |
| Controller unreachable from server | Build the explicit return path, not another outbound tools connection |

No user SSH account, server or key was used for the packaged validation. The repository includes mock-process/resolver tests, not a claim that your fleet is already enrolled.
