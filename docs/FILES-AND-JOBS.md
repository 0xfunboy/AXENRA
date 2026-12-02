# Files, editing, transfers and process jobs

## Root-relative file service

A file request names a registered session and a relative path. A local session resolves inside its registered root; a remote session is forwarded with the pinned host/definition evidence. No arbitrary absolute root supplied by a browser page is trusted. Private AXENRA state is denied even if a careless broad workspace would otherwise include it.

The explorer returns paged directories with at most 500 entries per page, normally 200. The bounded scan refuses oversized directory inventories rather than allocating unbounded memory. Paths and symlinks are checked by the workspace resolver. These checks are not a substitute for OS-level controls against a malicious same-user process racing the filesystem.

## Document identity and revisions

Opening a file captures its session, path, content and revision. The document's target is independent of the active explorer selection. Changing from server A to server B while A's file is open does not move the save to B. Delayed file reads are discarded if the navigation generation changed.

The editor accepts UTF-8 text up to 2 MiB and refuses binary/NUL data. Read results include content, size, ordinary mode bits and a content/mode revision. Save requires the exact expected revision; creating a new file requires the explicit `missing` expectation. A concurrent change yields a conflict instead of last-writer-wins overwrite.

Atomic replacement preserves the existing ordinary permission bits, including executable scripts. This does not promise preservation of every platform ACL, alternate data stream, security label, hard-link relation, extended attribute or ownership arrangement. Those metadata semantics require additional target-platform qualification before editing special files.

The UI includes find, whole-document comparison, rename, folder creation and retained in-memory dirty buffers on network errors. It does not provide syntax highlighting, language servers, IntelliSense or the full CodeMirror/Monaco feature set. A process or browser crash may lose an unsaved editor buffer; the durable pending-dispatch store protects chat admission, not unsaved document text.

## Rename and collisions

Rename checks the source revision, locks the involved document paths and refuses an existing destination. It is not an overwrite-move operation. A failed remote request must be checked by observing the original and destination paths before an operator retries with a new intention. A caller should not infer “rename never happened” from a transport timeout.

## Transfers and attachments are different

The retained transfer manager supports bounded chunked file transport with offsets, hashes, status, commit and abort. Transfer operations are explicitly scoped to a registered root; controller private storage is not transferable as agent workspace data. For remote nodes the administrative forwarding path invokes the remote transfer manager under the enrolled session; a local reference is not an SFTP root.

The text editor does not silently switch to a destructive binary-overwrite path when a file exceeds its limit. Transfer commit has its own contract and must not be described as the editor's revision-aware save unless that expectation is actually supplied and validated. The UI does not claim to be a complete two-pane SFTP application.

Chat attachments are selected local bytes registered for a specific conversation and uploaded through the native ChatGPT composer. They are neither a remote mount nor permission to enumerate the local disk. See the chat manual for upload limits and scope.

## Explicit process jobs

`jobs.Spec` consists of `id`, `session`, `program`, `args` and `seconds`. Only sessions with `allowExec:true` may create jobs. The executable and argument vector are explicit; a shell is used only when you deliberately select a shell program. UI user-command submission is distinct from model-requested tools, which pass through tool approvals.

Jobs are persisted before launch. The same ID/root/spec returns the existing job; a changed payload under the same ID is rejected. There are at most eight active jobs and 500 retained records; deadlines range from one to 600 seconds. Nonzero process exit produces a failed outcome rather than success with a hidden exit code. Output is bounded by the workspace execution layer.

Cancel addresses an exact job and workspace. On Unix the process group is signalled by the execution adapter; remote and Windows semantics need platform tests. A daemon crash produces `unconfirmed` for potentially running jobs on restart, without automatic replay. Inspect actual OS process state before resubmitting side-effecting work.

A completed chat response does not prove a process exited successfully. A cancelled chat response does not kill a job. An editor save does not imply a Git commit. The activity view separates these outcome types.

## Execution is not filesystem confinement

The workspace root limits file-service operations and chooses a process working directory. It is not a jail for a child process. Commands running under the OS account can exercise that account's actual permissions, network access and executable capabilities. Use containers, restricted accounts, appropriate mounts and network policy for untrusted repositories. No password, elevated privilege or host-wide access is granted merely by importing an SSH alias.

This release has a job/output interface, not an interactive PTY terminal. Full-screen terminal applications, interactive passwords and terminal resize/session multiplexing are not presented as delivered functionality.
