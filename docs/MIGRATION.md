# Migration and rollback

## Upgrading the delivered Go 1.0 release

AXENRA 1.1 extends the **Svolo-Go 1.0.0-rc.1** data model. It preserves existing Go chat bindings, immutable request IDs, workspace definitions, remote pins, credentials and profiles by reusing the selected private directory. A rebrand must not generate a second controller and forget an uncertain request.

Data discovery first respects an explicit `--data` path. For defaults, an existing AXENRA identity/config wins; otherwise a recognizable `svolo-go` private directory is reused in place. Only a genuinely new installation gets the new `axenra` default. Client profiles use the same resolver. This is not a blind cookie import or a copy of live state.

**Stop the previous daemon, browser automation and OS supervisor before starting this binary against that directory.** Keep an offline complete backup of the private directory and source/release hashes. Reuse the exact directory explicitly during first acceptance. Do not point two daemons at it and do not restore a backup while either process is running. File locks reduce some risks but are not a substitute for the stop/backup procedure.

New task/desktop/MCP-surface documents are additive. Browser task records that indicate active execution are recovered as interrupted rather than automatically reopened. Existing chat uncertainty must be inspected before continuing. The same ledger is not automatically safe after restoring an older snapshot of state that predates external side effects.

## Identity and protocol compatibility

Responses publish both `X-AXENRA-*` and legacy `X-Svolo-*` identity headers. Clients accept either pin and reject contradictory values. Expected controller/workspace headers are validated under both names; an old remote node must not silently lose its identity check during a desktop upgrade. This is a security-compatibility alias, not the old product name in the interface.

The credential-vault environment lookup accepts the old `SVOLO_` spelling where that compatibility helper is used, with the explicitly supplied `AXENRA_` value taking precedence. This is **not** a blanket promise that every historic environment variable is an alias. Browser-local pending chat-dispatch markers are migrated from the old key prefix without generating a new request ID. Keep the same authenticated UI origin to preserve browser-local storage; a different origin requires reviewing the server ledger and any saved pending request separately.

Binary paths, service-unit names, shortcuts, generated VS Code tasks and scripts containing an explicit old command need an operator-reviewed update. No second supervisor is installed automatically to replace an existing one. Keep rollback binaries available, but run only one supervisor for the intended controller.

## Original Electron applications are a different case

The original Svolo Electron application and CGPTSteroids have different stores/runtime models. Do **not** point AXENRA at those private directories as though they were Go 1.0 data. Re-enroll reviewed SSH configuration and roots, sign into the dedicated real browser profile, bind exact ChatGPT URLs, issue new scoped credentials and inspect all previous uncertain work before resuming. Do not copy authentication cookies or plaintext credentials into an agent-accessible project.

Native Electron embedding, dedicated VSIX behavior, a rich IDE editor, PTY terminal and provider-based schedulers were not present in the delivered Go baseline. This update does not claim to restore those by relabelling an alternative. See FEATURE-MATRIX.md for the exact product boundary.

## Remote nodes and SSH

No uploaded source analysis or ZIP extraction changes a live server. Detect the existing daemon before bootstrap and review the binary, path, OS owner, identity and workspace mapping. Replacement remains explicit. Upgrade the controller and one disposable node first, verify both old/new identity headers, then proceed with an accepted deployment plan. Do not replace a user-maintained supervisor or watchdog with a competing service.

The Go tools daemon can run on a headless node. Ordinary ChatGPT still needs its authorized browser session on a suitable controller machine. An outbound SSH connection from desktop to server does not automatically establish an inverse path from server to desktop.

## Rollback after new work

Stop the new process and revoke external authority as needed. Preserve its full ledger and task archives. Determine which external actions, file writes and OS jobs already occurred before starting an older binary or restoring state. Old binaries do not understand the new task/desktop documents; they cannot certify that the new browser operations never happened. Rollback is not an external undo, and uncertainty must not be erased just to recreate a green status.
