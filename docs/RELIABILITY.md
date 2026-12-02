# Reliability, evidence and honest outcomes

## Separate four questions

Was a request durably admitted? Was the intended browser/server action attempted? What result was actually observed? Does that observation satisfy the user's goal? These are different questions. The interface and store must never turn a successful HTTP response or a terminated model turn into an unsupported business-success claim.

Chat delivery has its existing immutable request ledger. Isolated browser tasks add another durable operation registry. Process jobs have explicit IDs and OS lifecycle. A browser frame has an expiring one-use input capability. None of those IDs is interchangeable with a chat turn, a task revision or a remote workspace pin.

## Persist first, act second

Task Begin writes a pending receipt before starting an owned-browser operation. It rejects concurrent state/revision conflicts and conflicting reuses of an ID. Finish checks the exact task generation and lease before accepting outcome/evidence. Invalid evidence must not mutate even an in-memory slice of the stored record; tests cover that failure path. Crash recovery classifies ambiguous receipts, not repeatable work.

A network timeout cannot distinguish a lost response from an unexecuted action. Automatic retries are appropriate for a bounded read of metadata, not a new externally visible action. The UI stores the action envelope before dispatch and preserves it after uncertainty. Recovery may re-read, acknowledge or explicitly retry the *same* ID; it must not silently create a fresh ID. Same-ID replay returns the existing receipt, including pending/unconfirmed states, without redoing an admitted operation.

## Observation versus verification

The Browser pane is an observation surface. Viewing tab B must not direct tools away from tab A. Changing viewport is an explicit operation and invalidates geometry-sensitive targeting. Input from a sampled image requires current ownership and a matching frame capability, with DOM/geometry checks in a protected isolated world. The old input route is not described as having guarantees it does not implement.

Task verification records exact configured checks and time/generation. URL/title/text/visibility/image readiness and artifact integrity each prove a limited fact. A correct screenshot hash proves bytes match their record, not that a website's statements are true. No check means no verified state. A failed check remains visible. Verification history survives later human intervention even though current verified status is invalidated.

## Authority changes revoke stale work

Human takeover increments browser control generations, cancels pending approvals and invalidates child-task leases. Desktop grants and streams use an independent generation bound to the workspace/endpoint. Both read-only and interactive revocations are enforced server-side. The agent cannot resume a child merely because the parent was returned to tools. Chat pause, exact-turn stop, browser takeover and OS job cancellation remain different controls.

An already completed website submission, file write or shell process cannot be undone by revoking its capability. The control plane prevents stale *future* authority where implemented; it does not promise transactional rollback across arbitrary external systems.

## Bound retention without losing identity

The task store refuses capacity overflow instead of silently dropping deduplication entries. Closed tasks can move to per-task archives with their IDs and receipts preserved. Archive-before-remove ordering permits recovery after a partial write. Historical verification retention is explicitly bounded to sixteen records. Event journal consumers must respect gap/truncation indicators and refresh state rather than treating a missing interval as no activity.

## Before resuming uncertain work

Read the original request and receipt, inspect the intended browser/server, and identify whether the side effect occurred. Confirm that the controller, chat, task parent, SSH host and root definition still match. Dismiss or acknowledge uncertainty only with an explicit operator reason where the relevant route supports one. A successful test suite is not evidence about an unobserved live request.

The final test inventory and runtime limits are in VALIDATION.md. Initial test-harness/compositor findings and corrected UI regression scenarios are retained in the release evidence. No user account or production server was exercised merely to make the acceptance dashboard look complete.
