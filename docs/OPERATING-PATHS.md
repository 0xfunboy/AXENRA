# Operating paths

## Local chat-only work

Start the controller and open the Go control room. Bind a normal conversation to a registered local workspace, then open the native ChatGPT window. Sign in and Prepare. The first message follows `UI/CLI -> persistent input -> browser ensure -> composer guards -> dispatch -> observed receipt -> observed response`. No tool call is required merely to talk.

A root-page binding becomes associated with the actual conversation URL observed after creation. Subsequent work uses that exact URL. An existing chat can be registered directly with its conversation URL. Chat titles, the most recently focused browser tab and the currently selected directory are not reliable identities and are not used as substitutes.

## Chat controlling one remote project

Import a trusted SSH alias, deploy or enroll the Go tools daemon, connect and verify its identity. Register a root on that daemon. Register the local remote-session reference, preserving its identity/root-definition pin. Bind the conversation to that reference and create the MCP connector for that chat.

An MCP call then passes through the public tools handler, connector scope, ownership check, single-action approval when needed, explicit workspace selection, remote identity verification and the remote daemon's root check. Results return through the same route. The public endpoint never exposes the root admin listener.

## One conversation using multiple servers

Edit Workspace scope and explicitly add each allowed session. Recreate the connector after a scope change; old capability scopes do not silently expand. `workspace-targets` reports allowed targets and `workspace-call` routes a specific operation by session. Wrappers cannot recursively authorize additional wrappers or escape their allowlist.

A request retains the binding snapshot under which it was admitted. Moving the explorer to another server while the request runs has no effect on its authority. A local file displayed in the editor retains its file-session ID even after another root is selected. Use visible IDs/names and inspect the target before approving a modification.

## Wake an existing controller from the same machine

`ensure --chat ID` prepares an already running controller without submitting a dummy prompt. It may recover an already approved auto-start tunnel. The response includes chat readiness and separate transport observations; public reachability and the account's connector remain `not_verified` until an actual user-directed check is performed.

`wake --chat ID` additionally has explicit permission to start the local application process when it is not running. It does not turn on the computer, unlock the OS account, bypass browser login or create an unapproved tunnel. Do not use `ensure` errors as a reason to silently create new conversations or request IDs.

## Trigger the desktop from an SSH server

An outbound connection from the desktop to a tools server is not a return route to the desktop. Configure an explicit SSH client profile that can reach the desktop controller and names an absolute remote CLI/data path with a pinned controller ID. Alternatively provide an authenticated local loopback forward plus a restricted trigger token.

The SSH RPC route sends JSON through stdin. It does not insert a prompt into shell syntax. The forwarded route only uses a loopback HTTP address. A profile that merely points to a forwarded port cannot cold-start the computer at the far end; a separately authorized launcher is required. Remote-SSH VS Code tasks run on the remote extension/task host, so configure the return profile there.

## Human takeover

Take control pauses automated chat activity and revokes obsolete tool ownership generations across the chat's allowed sessions. The actual ChatGPT surface remains available to the user. Pending tool approvals are stopped so a stale click cannot resume work after takeover.

This is not the same as cancelling a running OS process. Stop exact turn targets the observed assistant turn; cancel job targets a specific process job. A file already saved, external purchase already confirmed or command already executed is not rolled back by either action. Inspect independent outcomes before resuming.

## Browser challenges and drafts

When the site requires login, account verification, an unsupported composer, an existing manual draft or a native approval, AXENRA reports the condition and leaves the native interface available. It does not overwrite the draft, click approval automatically or switch to an API provider. Complete the user action in the real page, then reassess the pending request by its original ID.

## Crash after dispatch

On restart, pre-dispatch work can be classified as not sent. Anything that crossed an uncertain send boundary becomes unconfirmed rather than being queued again. Inspect the conversation and choose reconciliation. Dismissal is a recorded operator decision, not proof that no message was sent. An uncertain request blocks new sends in that binding until addressed, reducing accidental double actions.

## Remote tools without a desktop

A headless Go tools daemon is valid for files, Git, jobs and other explicitly configured capabilities. It is not an unattended browser-account controller. Setting `--headless` does not create a supported way to bypass ChatGPT authentication or guarantee a browser session after the graphical user signs out.

## Browser-only access to the control room

The control room is web technology served by the Go daemon but the admin listener remains private. Reach it through an authenticated SSH forward, with the correct controller identity and a separately authorized login ticket. The filesystem and SSH configuration remain those of the controller, not those of the computer that displays the page. There is no public multi-tenant web hosting mode in this release.

## Isolated browser task path

Select an enrolled workspace, create a task definition and inspect its checks. No browser starts until Open is chosen. The task uses a separate profile; observing it does not expose the ChatGPT account tab. Execute reviewed actions, save evidence and Verify checks. Takeover invalidates current authority/evidence. After a crash or timeout inspect the original receipt through Recover dispatch. Close and archive when appropriate; do not remove deduplication records merely to free UI space. Full API/lifecycle details are in BROWSER-AND-TASKS.md.

## Dedicated machine path

Select a registered desktop workspace, bind a preconfigured literal-loopback RFB endpoint, explicitly acknowledge the dedicated session and choose View only. A private authenticated WebSocket carries actual pixels through the server broker. Request Take control separately for a short-lived human input lease. Revoke/Unbind terminates outstanding authority. AXENRA does not provision that desktop or let ChatGPT acquire this user-only capability. Use MACHINE-VIEW.md before configuring the endpoint.

## Evidence and reduced MCP vocabulary

Evidence shows registered artifacts for the selected workspace or isolated task. Retrieval verifies hashes. Task details preserve explicit check results and operation receipts. MCP tool surface selects full or compact discovery with matching dispatch enforcement; changing it requires connector reinitialization, not a different model. A captured image, a correct checksum and a passed check each establish only their stated fact.
