# Security and trust boundaries

## Threat model

The owner controls the desktop account, enrolled SSH aliases and authorized workspace roots. Web pages, repository contents, returned model text and third-party tool outputs are untrusted input. A malicious program already running as the controller's OS user can often access that user's browser/profile or files; this application is not a same-user malware sandbox.

The design prevents accidental cross-workspace routing, many stale-action races and unauthorized use of private control routes. It does not claim to isolate arbitrary shell code merely because a working directory was selected.

## Four separate credential types

The private admin token governs the application. A browser UI cookie governs a logged-in control-room session. A scoped trigger grant permits limited operations on selected chats. A public MCP capability permits the declared tool scope. These credentials are not interchangeable.

A connector URL contains a secret. A token hash in the registry prevents plaintext registry disclosure but does not make the displayed URL safe to log. Revocation removes authority from future requests. In-progress external side effects cannot necessarily be undone by revocation.

Trigger actions cannot approve tools, rebind a chat, create another grant or inspect the credential vault. Exact controller identity is checked on clients and mutations. Remote workspace-definition pins are checked separately from host identity.

## Credential vault and private state

The credential vault uses AES-256-GCM and requires an externally supplied 256-bit wrapping key. The key must be held by an appropriate external secret manager or user workflow; this release does not automatically integrate every platform's OS keychain. It is not written beside the encrypted credential file. Lock drops the in-memory key/reference values, but Go's runtime is not claimed to provide perfect forensic zeroization of every historical string copy.

Browser profiles, cookies, conversation text, screenshots, request ledgers, attachment bytes and event journals are **not all encrypted by this vault**. Protect the whole data directory with OS permissions and disk/backup encryption. Existing directory ACLs on Windows and special filesystem semantics require platform review. Do not register private state as a workspace or expose it through a transfer route.

AXENRA does not copy SSH private keys into its state. It delegates to trusted OpenSSH configuration/agents and retains references. There is no automatic host-key acceptance or agent forwarding.

## Browser isolation

ChatGPT uses a private account profile distinct from work-browser sessions and the local control room. Model browser tools cannot target the conversation/login/approval surface. A user may interact with that surface through explicitly privileged controls, causing takeover rather than competing with the model.

The browser debugging interface is powerful. Keep it on the private local transport and protect the profile. A normal Chromium sandbox is required. `--no-sandbox-test` additionally requires a test-only environment switch and is not a production deployment option. Never set it to resolve a normal account/login issue.

The DOM adapter reads bounded, selected, browser-visible conversation evidence. It does not fetch hidden network endpoints, extract account tokens or expose private analysis content as a reply. New website behavior should fail to an explicit unconfirmed state, not broaden extraction automatically.

## Approval and control generations

Each modifying model tool action has an expiring single-use approval. Human takeover cancels pending approvals and invalidates prior automation generations. Approval is checked again against current control before execution. A late approval cannot act as authority to reclaim a browser or workspace after the user intervened.

Read-only does not mean harmless in every context: reading credentials or a large private tree would still be sensitive. Root selection and private-state guards apply before any read. Only explicitly authorized roots should be enrolled.

## HTTP and network exposure

The admin/UI server binds explicit loopback addresses and rejects inappropriate Host/Origin requests. Cookies are HttpOnly and SameSite Strict; local HTTP is intended only for loopback or an SSH-protected path. The public tools listener has a separate handler with no admin route access. HTTPS belongs on the reviewed external tunnel/reverse proxy, never on a blanket forward of the control API.

External MCP tools and cloudflared are executable trust inputs. Review their commands/configuration and do not assume Go-only application source makes external tools safe. The default product does not install arbitrary dependencies, execute a repository setup script or replace an upstream application automatically.

## Filesystem and process boundaries

File APIs use root-relative paths, symlink checks, private-state denial and revision-aware writes. They are not a universal defence against hostile same-user path races, kernel bugs or alternate stream/ACL surprises. Untrusted repositories should run under OS-level isolation.

An explicit command can access what its OS account can access. Command approval is therefore a grant to run that executable/arguments under that account, not a promise of containment. Use dedicated users, containers and network policy for risky execution. Inspect exact command and target rather than approving solely because the conversational explanation sounds reasonable.

## Incident and recovery practice

On unexpected target identity, stop issuing work and preserve logs. On a suspected leaked connector/trigger, revoke it and review its permitted scope. On a changed host key, verify it through a trusted channel. On ambiguous delivery, inspect the original request and actual conversation before another send. On a process crash, check the real remote process state; do not assume the local record killed it.

Back up private state only through a protected operator workflow while the daemon is stopped or with a consistent filesystem snapshot. Restoring a backup can restore old credentials and deduplication history; account for revocations and already executed external actions before resuming.

## New task, image-input and desktop boundaries

Reserved task browser IDs cannot collide with registered workspace IDs. Parent scope is resolved from the durable definition, not caller-supplied authority. Human parent takeover invalidates active child leases and pending approvals. Task archives retain request identities. Current verification is invalidated by generation changes even if historical results remain visible.

Frame IDs expire and are consumed before input; scope, tab, epoch, DOM revision and geometry are rechecked in an isolated world. This reduces stale-image input but does not prove visual immutability of video/canvas/animation. Existing compatibility input routes are not upgraded merely by changing their names.

Machine bindings require a literal loopback RFB address and explicit dedicated-desktop acknowledgement. Loopback is not encryption or proof of OS isolation. The operator secures any remote hop. Authenticated cookie/bearer and same-Origin validation are required in addition to a one-use ticket. Server-side RFB filtering enforces read-only and short-lived human control; revocation applies to connected sessions. Public MCP cannot reach these administrator routes. Unsupported encodings, oversized frames/queues and unknown security types are refused. No arbitrary remote TCP destination or agent desktop tool is added.
