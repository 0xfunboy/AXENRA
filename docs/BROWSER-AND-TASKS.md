# Browser workbench and durable tasks

## Three surfaces, three security roles

The ChatGPT browser is the model's authentic account/conversation surface. The ordinary work browser belongs to an explicitly registered workspace. An isolated browser task receives a separate managed profile named through the reserved `task-` browser-session namespace. Task definitions point to a parent workspace but do not inherit the ChatGPT browser's cookies. Never grant generic browser tools access to the controller UI, account login or approval surfaces.

The original uploaded desktop application used Electron and `WebContentsView`, which embeds Chromium. AXENRA retains the delivered all-Go architecture: a Go server and Go/WASM UI, with an installed Chromium-family browser controlled over CDP. The app window, sampled browser pane and native ChatGPT window are not interchangeable implementations of native browser embedding. CEF/Electron were not added as a hidden dependency.

## Observe without changing where tools work

The Browser pane lists owned tabs. Clicking a tab for observation selects what the pane shows, not the agent's active tool target. **Use this tab** is the explicit targeting operation. **Follow tool tab** clears the observational selection and follows the engine target. This distinction remains valid when an agent continues working in another tab.

Capture obtains the current frame. Auto update requests sampled observations only while the pane/document is visible; it is not a full-motion desktop stream. Fit preserves the full captured image within the available view, while explicit scale settings allow scrolling. Viewport presets change the real browser geometry; they are not merely visual zoom. Resizing invalidates geometry-sensitive references. Background tab observation must not silently focus or activate that tab.

## Protected manual input

The new `/v1/browser/frame` path returns image bytes and a one-use frame ID tied to the browser session, observed tab, control epoch, document, DOM mutation generation and geometry. The ID expires after eight seconds; the pending capability table is bounded. Input requires human control and the exact same scope. The controller consumes the capability before attempting a side effect and checks it again against current document/geometry facts. Coordinates use CSS pixels, not raw screenshot pixels or OS desktop coordinates; DPR is accounted for.

The document/mutation probe runs in a CDP isolated world, rather than trusting a mutable page-global counter. A website cannot reset that counter from its ordinary world. Navigation, visible DOM mutations, scrolling, viewport changes or takeover invalidate old input. A refused input is not replayed automatically; capture a new frame and deliberately choose the action again.

This is not a formal proof that pixels have never changed. Canvas, video, CSS-only animation and last-instant external page changes may not be fully represented by a DOM mutation observer. Prefer semantic assertions and current element references for critical actions. Legacy `/v1/view` and `/v1/input` remain compatibility paths with their pre-existing guarantees; they do not automatically gain the new capability protocol.

## Create and execute a task

A task has an immutable ID, parent session, title, starting URL and up to sixteen checks. Creating it writes the definition only. Opening it is a separate explicit operation and creates its dedicated browser. Every mutating operation carries the current task revision and a persistent request ID. Same ID with the same operation returns its existing receipt; changing the payload under that ID is refused.

The UI supports creation with a single check; the API supports the complete checks array. For example, with an existing authorized `project` workspace:

```json
{
  "id": "docs-review-001",
  "session": "project",
  "title": "Verify documentation page",
  "url": "https://example.com",
  "checks": [{"kind":"title","expected":"Example Domain"}]
}
```

Save this as `task.json` and run:

```sh
axenra api --method POST --path /v1/tasks --request-file task.json
axenra api --method GET --path '/v1/tasks?id=docs-review-001'
```

An open action is a separate immutable document using the actual returned revision:

```json
{"id":"docs-review-001","revision":1,"requestId":"open-docs-001","action":"open"}
```

Submit it to `POST /v1/tasks/action`. Read the returned task revision before preparing another action. A successful HTTP response can contain a failed or unconfirmed receipt; inspect the receipt and task state, not just the status code. Commands `call`, `verify` and `close` use the same envelope. `call` additionally supplies `tool` and `arguments`. Lifecycle methods and upload authority cannot be smuggled through arbitrary task primitives.

## Explicit verification, not optimistic completion

Checks support exact URL, exact title, exact text on a target, visible target, loaded visible image and a previously registered artifact ID. Artifact checks call the hash-verifying artifact reader. A task cannot become verified merely because it has no checks or because a tool returned without an error.

A verification records each check, passed/failed detail, timestamp and task generation. Every check must correspond to the configured definition and current generation. An ownership transition invalidates the observations. Failed checks produce `needs_review`; browser failures can leave `unconfirmed` receipts or an interrupted task. The last sixteen verification records are retained independently from current status. "Verified" means precisely these checks passed at that recorded moment, not that the external business objective is proven for all time.

## States, takeover and restart

`queued` means no opening operation has completed. `active` means the task is usable but unverified. `verified` requires explicit current evidence. `needs_review` requires human attention after a failed check or invalidated result. `interrupted` is the conservative recovery state when browser execution cannot be established. `closed` retires the browser but retains records and artifacts.

Taking human control of a parent workspace cancels its pending approvals and invalidates all active child task leases. A late result from an old generation cannot mark a task verified. Returning parent control to tools does not implicitly return every child task. The UI can explicitly grant the chosen parent/task pair after confirmation.

On restart, durable task definitions, receipts and archives remain. Previously open runtimes are not assumed alive: they become interrupted, pending receipts become unconfirmed, and no browser action is automatically replayed. Close an interrupted task after reviewing the real external outcome; create a deliberate new task only when repetition is understood and authorized.

## Retention and dispatch recovery

The active registry is limited to 256 tasks and each task retains at most 256 operation receipts. Full registries fail explicitly instead of dropping deduplication records. Close and archive old tasks to free active capacity. Archiving writes a per-task archive before removing the active record; a crash between those steps is recoverable. Archived IDs remain reserved and their earlier receipts remain queryable. Archive listing is paginated in groups of at most 200, using an `after` ID cursor. Closing/archiving does not delete saved screenshot evidence.

The UI persists the operation before sending it. A stale card is detected before a new dispatch is recorded, refreshed and requires another explicit choice. A race after this preflight can still produce a conflict. **Recover dispatch** reads the original ID and current registry. It can acknowledge a terminal receipt, clear a provably non-admitted stale-revision request, or explicitly retry the exact original request and revision. It never invents a replacement ID or automatically resends an uncertain operation. Browser-local storage failure blocks submission rather than silently losing recovery state.

## Source map and tests

`internal/taskboard/` owns persistence, leases, outcomes and archives. `internal/server/tasks.go` applies registered-parent, actor and MCP boundaries. `internal/browser/frame.go` owns frame capabilities. `cmd/axenra-ui/workbench.go` implements the UI state and dispatch guard. Task scope/retention tests, actual Chromium frame tests and the actual Go/WASM task workflow are included. Current-page login and real external websites still require deployment acceptance.
