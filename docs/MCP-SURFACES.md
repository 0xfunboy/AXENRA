# Full and compact MCP tool surfaces

Full is the compatibility default. It preserves the existing direct browser tool names along with the approved workspace/project tools. Compact removes direct browser primitives from model-facing discovery and exposes the unified `browser-operation` plus `browser-schema` workflow instead. Task operations remain available as `task-action` and `task-status`; authority still comes from the bound parent workspace.

Open **MCP tool surface** in Activity or query `GET /v1/mcp-surface`. The response reports the mode and actual base-tool count. To change mode, PUT a reviewed document:

```json
{"mode":"compact"}
```

```sh
axenra api --method PUT --path /v1/mcp-surface --request-file compact.json
```

Changing the surface invalidates existing MCP sessions. Reinitialize the connector in the ordinary ChatGPT conversation before relying on a new tool inventory. It does not change providers, send a prompt or grant additional permissions. Switching back to `full` preserves direct-tool compatibility.

`browser-schema` with no tool name returns the supported primitive schemas without launching a browser. A model can inspect the desired action and then call `browser-operation` with its name and arguments. Compact is a discovery/dispatch contract, not evidence of reduced token usage or improved model performance on this account; those benefits require measurement.

The same published-tool predicate governs both listing and invocation. A caller cannot bypass compact mode by guessing a hidden primitive name or routing it through `workspace-call`. Registered external MCP tools remain separately configured and authorized. The private administrator tool console has administrative authority and is not the published model contract; do not expose it as an unauthenticated workaround.

The public MCP handler serves only the secret capability route on its separate listener. It cannot mint desktop tickets, retarget task parents, read the admin configuration or approve its own writes. Existing binding revisions, additional-workspace allowlists, remote identity/root pins and expiring single-action approvals remain in force in both modes.

Tests include full/compact list-call symmetry, hidden primitive denial, parent scope, task execution grants and unchanged full-mode defaults. The generated catalog lists base definitions, not the exact final per-connector list after scoping and optional external-tool configuration.
