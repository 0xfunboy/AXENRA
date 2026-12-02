# CLI and controller profiles

All examples use `axenra` on PATH; the same commands work with the explicit platform binary path. Use `-h` after the relevant command for the implemented flags. Options follow the selected subcommand. JSON examples below contain placeholders that must be replaced with IDs returned by your controller, not guessed from names.

## Lifecycle

```sh
axenra doctor
axenra start
axenra ui
axenra start --no-ui --data /absolute/private/data
axenra ensure --chat CHAT_ID
axenra wake --chat CHAT_ID
axenra service status --data /absolute/private/data
axenra service stop --data /absolute/private/data
```

`doctor` is observational. `ensure` needs a running controller and never sends a prompt. `wake` grants permission to start the selected controller process if absent, then prepare the chat. It does not establish a GUI session or unlock an account. A stale service file or identity mismatch is not silently treated as an equivalent replacement controller.

## Register a local root

Create a reviewed JSON file outside private state, for example `workspace.json`:

```json
{"id":"my-project","name":"My project","workspace":"/absolute/project","allowExec":false}
```

```sh
axenra api --method POST --path /v1/sessions --request-file workspace.json
axenra chat new --session my-project --name "Project review"
axenra chat list
```

The new command returns the generated conversation-binding ID and revision. To bind an existing ordinary chat, add `--url 'https://chatgpt.com/c/ACTUAL-CONVERSATION-ID'`; use the exact URL from the website, not the placeholder above.

## Admit once and observe

```sh
axenra chat send --chat CHAT_ID --text "Inspect the selected project without modifying it."
axenra chat send --chat CHAT_ID --stdin
axenra chat watch --request-id REQUEST_ID
axenra chat stop --request-id REQUEST_ID --turn-id OBSERVED_ASSISTANT_TURN_ID
axenra chat focus --chat CHAT_ID
```

Text mode persists a local request object before the network attempt. For automation, create one immutable request JSON and retain it:

```json
{
  "id": "review-20261016-001",
  "chatId": "ACTUAL_CHAT_ID",
  "revision": 1,
  "text": "Review the authorized workspace. Do not edit or run commands.",
  "attachments": []
}
```

```sh
axenra chat send --request-file request.json
axenra chat watch --request-id review-20261016-001 --timeout 20m
```

Use the current binding revision returned by the controller. `--request-file -` reads one complete JSON request from stdin. Retrying the identical request ID is different from repeating `--text` and generating a new ID. If an operation timed out, inspect its saved ID first. A watch deadline never authorizes a resend.

## Authenticated API helper

```sh
axenra api --method GET --path /v1/health
axenra api --method GET --path '/v1/inputs?id=REQUEST_ID'
axenra api --method POST --path /v1/files --request-file read.json
```

`read.json` might be `{"session":"my-project","action":"read","path":"README.md"}`. The helper discovers the actual loopback endpoint and credential file from the private data directory. It refuses HTTP redirects, checks the controller identity and bounds response size. It does not print bearer credentials unless you explicitly invoke a grant/token-creation operation that returns a new secret.

## Local profile

```sh
axenra profile --name desktop --data /absolute/private/axenra
axenra chat list --profile desktop
```

Profiles are stored under the selected user-configuration AXENRA directory, or the detected compatible Go 1.0 private directory, not in project files. A local profile references the private directory. A forwarded profile instead requires the exact loopback URL, credential file and controller ID.

## SSH profile back to the controller

```sh
axenra profile --name desktop-ssh \
  --ssh desktop-controller \
  --ssh-config /absolute/trusted/ssh_config \
  --remote-cli /absolute/bin/axenra \
  --remote-data /absolute/private/axenra \
  --controller-id ACTUAL_CONTROLLER_ID
axenra ensure --profile desktop-ssh --chat CHAT_ID
axenra wake --profile desktop-ssh --chat CHAT_ID
```

The alias must already be trusted. The direct SSH RPC transport requires absolute POSIX paths on its target. It uses batch mode, strict host-key checking and no forwarded agent. JSON travels on stdin to a fixed control command. It does not depend on the remote interactive PATH. An SSH profile grants the authority of the remote OS account, so do not give it to a caller that should only possess a trigger token.

## Forwarded scoped profile

After establishing an authorized loopback SSH forward, store the displayed-once trigger token in a private file and create:

```sh
axenra profile --name trigger \
  --url http://127.0.0.1:17331 \
  --token-file /absolute/private/trigger.token \
  --controller-id ACTUAL_CONTROLLER_ID
axenra ensure --profile trigger --chat CHAT_ID
```

The token may only authorize selected chats/actions. It cannot list admin configuration or approve its own tool actions. This profile does not have a machine-launch authority; `wake` cannot turn an HTTP forwarding definition into SSH access.

## Compatibility tool commands

`catalog` prints the built-in schemas without opening an account. `call --session ID --tool NAME --args JSON` is an explicit administrator tool invocation, not a model inference. `mcp` exposes a daemon's tools to a stdio MCP client using a scoped token. These are management/tool routes and do not introduce a second model backend.

## Task and machine management

The new management routes are available through the same identity-pinned `axenra api` helper. Use the task JSON and action examples in BROWSER-AND-TASKS.md. Query a durable task/receipt before deciding to repeat anything. `GET /v1/machines` is passive; desktop binding and ticket issuance are separate explicit admin operations. Do not distribute an administrator token to a server that only needs `ensure` or `send`; use an expiring scoped trigger profile instead.
