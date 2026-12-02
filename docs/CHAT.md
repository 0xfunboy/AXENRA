# Ordinary ChatGPT lifecycle

## Binding contract

A binding records `id`, `name`, `account`, exact `url`, primary `session`, optional `additionalSessions`, revision, control epoch, pin status and pause status. Remote metadata is filled from registered sessions. The account value identifies a local dedicated browser profile, not an API account token. Creation/updates use an expected revision; changing a binding while a request is active or uncertain is rejected.

Allowed URLs are the ChatGPT root or supported exact ordinary conversation paths on `https://chatgpt.com`, including the ordinary conversation path under a custom GPT. Query strings, credentials in URLs, alternate origins and opaque arbitrary pages are not accepted. New-chat navigation must be reconciled to the actual created conversation URL.

## Admission and state

An input contains an immutable request ID, binding ID/revision, user-authored text and optional registered attachment IDs. IDs are persisted before transport. The same ID with the same payload returns the existing request. Reusing it with different content is a conflict. Up to 32 queued inputs per conversation and 20,000 ledger records are allowed; reaching retention limits fails explicitly instead of pruning deduplication IDs behind the caller's back.

The meaningful progression is:

```text
queued -> preparing -> sending -> delivered/running -> completed
                         |                  |
                         +--> unconfirmed <-+
pre-dispatch failure -> not_sent
explicit user interruption -> interrupted/cancelled as observed
```

Exact intermediate observations may vary with the website. `202 Accepted` means admission only. `completed` means a terminal assistant response was observed, not that every requested real-world or repository operation succeeded. Tool results, file revisions and test outputs remain the evidence for task completion.

## Send guards

Before dispatch the driver checks the bound page, account/login condition, composer readiness, native approval surfaces, current busy state and pre-existing human draft. It does not blindly press Enter or substitute another tab. Attachments are resolved only from the controller's chat-scoped registry; arbitrary local paths from model output are not accepted.

The driver handles legacy textarea and newer contenteditable composers. Text must remain visible and the receipt must match the expected user message. If evidence becomes ambiguous, the controller preserves uncertainty. Browser-native upload errors or challenge screens are not treated as successful delivery.

## Completion evidence

A missing Stop button is insufficient proof of completion. The adapter uses visible, anchored user/final-assistant data and explicit terminal fields where available. The narrow page projection excludes private analysis content, account objects and arbitrary application state. If the current website no longer supplies recognizable terminal evidence, automatic completion tracking fails closed.

A native DOM selector containing the site's word `codex` identifies an approval surface only; there is no Codex backend behind it. That surface is detected precisely to avoid clicking through a user's consent.

Selectors and site state are compatibility-sensitive. The local synthetic Chromium fixtures validate the adapter logic but cannot prove that every account, language, experiment, model or future page version behaves identically. Qualify against the real account after browser/site changes and keep the native window usable as the authority.

## Attachments

Register an attachment through `/v1/attachments`, supplying the bound chat, a simple filename and base64-encoded bytes in JSON. Each file is limited to 8 MiB; a request may reference at most eight registered files. Stored bytes are rehashed before use, and attachments cannot be reused across unrelated chats by guessing IDs. Browser/site-specific upload limits may be stricter.

Attachment registration copies those selected bytes to private controller storage. Review sensitive material before uploading it to ChatGPT. The application does not upload the whole workspace when a folder is registered. There is no public endpoint for browsing attachment storage.

## Recovery and control

`/v1/inputs/reconcile?id=ID` reads the same conversation and attempts to reconcile an uncertain request. `/v1/inputs/dismiss` requires an operator reason and is not a declaration that the external action never occurred. The UI's pending dispatch record is immutable: a network timeout is recovered with the same saved request, never a new UUID.

Pause changes the ownership epoch and stops further automatic delivery. Resume grants a new current automation generation. Exact-turn stop requires both the request ID and the observed assistant-turn ID; an old response cannot be stopped by an unrelated request. Browser human input takes control rather than silently competing with an active dispatch.

## Privacy and operational limits

Ordinary message text, visible final responses, request evidence and selected attachments can be stored locally. Protect the private directory and backups. Browser cookies remain in a dedicated profile. No browser-cookie import, password extraction, anti-bot bypass or unsupported authentication automation is implemented.

There is no guarantee that closing a response stream cancels external work. There is no automatic “retry until it works” across a send boundary. Those restrictions are essential operational behavior, not omitted convenience features.
