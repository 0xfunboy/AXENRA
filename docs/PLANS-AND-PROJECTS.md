# Projects, Git and native Go task plans

## Project domain retained, inference loop removed

The Go project board, issue/repair reports, Git operations and task-plan files remain part of the single application. Task profiles provide reviewed goal/instructions/knowledge text that can be included in the ordinary user message. They do not create system-role authority, bypass ChatGPT's own instructions or select a provider model.

The board and issue data are scoped to the selected registered project. Combined read/write tool operations are treated conservatively for approval. GitHub integration is optional, requires the appropriate explicit user credential and has not been tested against a real account in this delivery. It is not used to infer the user's repositories automatically.

## Git operations

The tool/UI path supports inspecting HEAD/status/diff and explicitly reviewed worktree/commit operations. Arguments are constructed for the intended operation rather than concatenating model text into a shell command. Mutations require execution authorization and the model-facing approval path. A commit uses the captured expected repository state instead of inferring permission from “task completed.”

A successful assistant response is not proof of a Git commit. There is no automatic commit-per-plan-node behavior in this release; that option is rejected explicitly. Review the actual diff and resulting commit ID. Preserve uncommitted human edits and use disposable branches/worktrees when evaluating the tool path.

## Native ATP graph implementation

The former Python librarian has been replaced by Go parsing and graph mutations in `internal/atp`. Plans are `.atp.json` files inside an explicitly registered root. Bounds are 8 MiB and 4,096 nodes. Unknown dependencies, illegal states and cycles are rejected by mutation validation. The implementation preserves unrelated graph fields and ordinary file modes.

Operations include full/local reads, status/summary, activation, claim, release, completion/failure reporting, decomposition and future-graph patches. Claims record the worker and timing data. Completion may include bounded report/artifact references resolved inside the workspace. A reported completed node is a recorded claim, not a cryptographic proof that the external task was performed.

Mutations use an OS-backed plan lock, the document lock, expected graph version and a final compare before atomic replacement. The version token has a `g1:` namespace. It is not byte-for-byte compatible with the old Python canonicalization token. Obtain a fresh version from the Go librarian after migration rather than replaying cached old patch tokens.

The `project-plan` MCP tool exposes these native operations under the selected workspace and approval policy. It is not a general permission to read an arbitrary absolute file; the absolute plan path must resolve inside the registered root. Patch/report/subtask file arguments receive the same root/private-state treatment.

## Submit a plan through the ordinary chat

`/v1/atp/start` selects the bound chat and authorized session, loads the plan locally or through the pinned remote daemon and submits one durable ordinary-chat request. The plan is explicitly described as untrusted task data. A local request must match the registered root; a remote request must not inject a controller-local root.

The scheduler persists the admission boundary and original request ID. Repeated active admission for the same session/plan is refused. On restart across that boundary, uncertainty remains explicit. An observed completed response becomes `response_completed`, deliberately not `plan_completed`. Individual graph status, real tool results and verified output remain the evidence for actual execution.

The current scheduler does **not** run an autonomous provider-backed per-node worker loop. Hold/stop marks the plan run held; it does not by itself stop the actual assistant turn or cancel an OS process job. Use those specific controls separately.

## Expected workflow

Review a plan file and its dependencies first. Select the intended chat and workspace. Admit the plan once, then inspect tool calls and approve appropriate actions individually. Review generated reports, code changes and tests, updating graph state with the native librarian. Commit only after reviewing the actual diff. A board card, plan node and assistant message may represent related work but retain independent identities and states.

This preserves the useful project/planning paths while removing inference-provider dependency. It is not claimed as behavioral parity with every previous autonomous worker feature.
