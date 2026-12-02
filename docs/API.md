# Control and tools API

## Scope and discovery

This document describes the implemented management contract, not a hosted inference service. The application publishes private service metadata containing its current URL, token-file path, process ID and persistent instance ID. The CLI discovers that file. Never assume that any process answering on the expected port is the intended controller.

Admin requests use `Authorization: Bearer <private token>` or a validated browser session cookie. Sensitive responses are non-cacheable. Clients may send `X-AXENRA-Expected-Instance`; a mismatch is refused before mutation. Responses include `X-AXENRA-Instance`. A forwarded client must pin it. The private listener refuses non-loopback Host values and cross-origin requests.

`schemas/routes.json` is a source inventory, including denied legacy endpoints. It is not proof that every listed route is supported. `schemas/tools.json` is the exact generated built-in tool argument catalog. Most control mutations reject unknown top-level JSON fields. Malformed/unsupported requests generally produce 400, missing chat/request records 404, known revision conflicts 409 and authorization failures 401/403. Do not parse human error strings as a stable programmatic enum.

## Core routes

| Method and route | Input / result |
|---|---|
| `GET /v1/health` | Product/version, instance and readiness facts; admin only |
| `GET /v1/config` | Current versioned configuration |
| `PUT /v1/config` | Full Config object; last-writer-wins for bulk replacement, with bound-session guards |
| `GET /v1/sessions` | Registered local/remote sessions |
| `POST /v1/sessions` | Session fields: id/name/workspace/allowExec or pinned remote reference |
| `DELETE /v1/sessions?session=ID` | Explicit deletion, subject to binding guards |
| `GET /v1/chats` | Bindings visible to caller |
| `POST, PUT /v1/chats` | `{binding,expectedRevision}`; admin only |
| `DELETE /v1/chats` | `{id,revision}`; admin only |
| `POST /v1/ensure?chatId=ID` | Prepare browser and approved auto-start tunnel, no message |
| `POST /v1/readiness?chatId=ID` | Browser/readiness observation path; not a pure static metadata GET |
| `POST /v1/inputs` | `{id,chatId,revision,text,attachments}`; 202 admission wrapper |
| `GET /v1/inputs?id=ID` | Single durable request and outcome |
| `GET /v1/inputs?chatId=ID` | Requests belonging to a permitted binding |
| `POST /v1/chats/stop` | `{id,turnId}`; exact observed turn required |
| `POST /v1/chats/control` | `{chatId,paused}`; changes ownership generation |
| `POST /v1/chats/focus?chatId=ID` | Open/focus native bound conversation |
| `GET /v1/chats/view?chatId=ID` | Screenshot of bound real page; admin |
| `POST /v1/chats/input` | `{chatId,arguments}`; explicit human input and takeover |
| `POST /v1/inputs/reconcile?id=ID` | Reobserve the original conversation/request |
| `POST /v1/inputs/dismiss` | `{id,reason}`; recorded operator uncertainty disposition |

The input response contains `request`, `replayed` and an admission-only meaning. Do not convert HTTP 202 into a “task succeeded” notification. Binding revisions must be current; arbitrary browser tab IDs or chat names cannot replace them.

## Files, jobs and attachments

All text-file actions use `POST /v1/files` with `session`, `action` and root-relative `path`. `list` accepts `after`/`limit`. `read` returns content/revision/mode/size. `save` requires `content` and `expectedRevision`; `mkdir` creates a directory; `rename` additionally requires `destination` and the source's expected revision. The private-state guard and remote pin checks apply before access.

`POST /v1/jobs` accepts the exact `jobs.Spec` object: ID, session, program, args and seconds. `GET /v1/jobs?session=ID` lists that session's jobs. `DELETE /v1/jobs?id=JOB&session=SESSION` requests cancellation of the exact target. Admin invocation is an explicit user operation; agent-requested execution uses the approved tool path.

`POST /v1/attachments` accepts chatId, simple filename and JSON base64 bytes in `data`. The returned registered ID is the only attachment reference accepted in input requests. The total HTTP and per-file budgets still apply; transport encoding increases body size.

## Grants, browser login and MCP credentials

`POST /v1/grants` accepts label, explicit chat IDs, actions and RFC3339 expiry. Supported trigger actions are `read`, `ensure`, `send` and `stop`. The plaintext token is returned once. `GET` lists grant metadata and `DELETE ?id=ID` revokes it. A trigger is not an admin credential and cannot read config, mint more credentials, manipulate approvals or access other chats.

The UI launch operation uses `POST /v1/ui-ticket` to mint a short-lived one-use ticket. `POST /v1/ui/login` exchanges it for an HttpOnly/SameSite Strict session cookie. The launch ticket is removed from the location fragment after consumption. Browser login here means the local control-room session, not the user's ChatGPT login; those are separate security domains.

`POST /v1/connectors` creates the reviewed chat-scoped public MCP capability URL; `GET` returns metadata/private-file references, and `DELETE ?id=ID` revokes it. `/v1/tokens` and `/v1/mcp` retain private scoped-tools compatibility for local/stdio clients. The public listener serves only `/mcp/<secret>` and never the control routes.

## SSH management

`GET /v1/ssh/discovery` inspects eligible local user configuration locations. `POST /v1/ssh/import` first accepts path/SSH binary with `apply:false`; apply requires the preview digest and selected aliases. `POST /v1/ssh/resolve` evaluates only a reviewed host/digest. `/v1/hosts/detect`, `/v1/hosts/bootstrap`, `/v1/hosts/connect` and `/v1/hosts/disconnect` are explicit administrator operations.

`GET /v1/ssh/health?hostId=ID` and `/v1/ssh/sessions?hostId=ID` inspect the authenticated remote daemon. `POST /v1/ssh/register-session` registers a root on it. A subsequent local `/v1/sessions` enrollment pins the remote identity and workspace definition. No nested remote references are accepted.

The vault exposes status/lock and an explicit unlock endpoint requiring a 64-hex-character external wrapping key. Do not confuse a vault unlock key with an SSH identity file. Secrets are not accepted as arbitrary filesystem uploads into a project.

## Tunnels, projects and tools

`GET /v1/tunnel` returns private admin status. `POST` accepts configure preview/apply or start/stop actions; see `internal/server/unified.go` for the exact union body and the tunnel manual for consent rules. Readiness exposed to trigger callers omits private tunnel paths and child logs.

`GET /v1/tools` returns schemas; `POST /v1/tools/call` is explicit admin invocation. The MCP router is the model-facing route and enforces its independent scopes/approvals. `/v1/projects/board`, `/v1/projects/laments`, `/v1/projects/github`, `/v1/projects/atp`, `/v1/git`, `/v1/atp/start` and plan run/hold routes expose their bounded domain operations. Remote project calls pass through the registered remote session.

Events can be read through `/v1/events`, cursor and stream routes by authorized administrators. Trigger users should observe only their request records. `/v1/daemon/stop` is an explicit authenticated lifecycle action.

## Explicitly unavailable routes

Former provider `/v1/runs` and runtime inference paths do not start an alternate model. Electron/browser-extension bridge endpoints are rejected. Native OS-wide computer automation reports unavailable and cannot be enabled by changing a settings boolean. Denied routes are retained only as clear compatibility errors, not secret alternative implementations.

This is a private single-owner control plane. It is not a public multi-user REST platform, and a bearer token does not supply tenant isolation if the listener is exposed incorrectly.

## Workbench routes added in 1.1

| Route | Contract |
|---|---|
| `GET/POST /v1/tasks` | Query by ID or parent session / create an explicit Definition; no browser startup on create |
| `GET /v1/tasks?archived=1&session=ID&after=CURSOR` | Archived task page, up to 200 entries; archived IDs remain reserved |
| `POST /v1/tasks/action` | `{id,revision,requestId,action,tool?,arguments?}`; action is open/call/verify/close; read receipt state |
| `POST /v1/tasks/control` | `{id,revision,owner}`; explicit human/agent transition and evidence invalidation |
| `POST /v1/tasks/archive` | `{id,revision}`; requires closed task, retains receipts/artifacts |
| `GET /v1/tasks/tabs?id=ID` | Owned task tabs, without changing tool target |
| `GET /v1/tasks/view?id=ID` | Compatibility task screenshot; not a frame-input ticket |
| `GET /v1/browser/frame?session=ID&taskId=OPTIONAL&tab=OPTIONAL` | Captured image with scoped expiring one-use input capability |
| `POST /v1/browser/frame-input` | `{session,taskId?,frameId,arguments}`; exact human scope required |
| `GET /v1/machines` | Passive local/SSH/bound-desktop inventory |
| `GET/PUT/DELETE /v1/machines/desktops` | List, bind `{session,address,dedicated}` or delete using session query |
| `POST /v1/machines/ticket` | `{session,interactive,acknowledge}`; one-use short-lived ticket |
| `GET /v1/machines/stream?ticket=TOKEN` | Authenticated same-Origin WebSocket upgrade; never public MCP |
| `POST /v1/machines/revoke` | `{session}`; invalidates pending and connected viewer generations |
| `GET/PUT /v1/mcp-surface` | Observe or change `{mode:full|compact}`; PUT invalidates MCP sessions |

These direct routes require administrator authority; trigger credentials do not acquire them. The scoped MCP task tools use the same engine/store through their own parent and approval checks. Direct browser primitives cannot bypass a compact published surface by guessing a name.

Task action responses are envelopes containing task, receipt, result, replayed/executed and an explanatory note. A replay may return an existing pending/unconfirmed/failed receipt. HTTP success is not task verification. Never generate a new request ID merely because the response was lost.

Legacy `X-Svolo-*` and new `X-AXENRA-*` identity pins are accepted and emitted together. Contradictory pins are rejected before mutation. A remote response lacking the expected usable identity is not accepted as a successful compatible daemon.
