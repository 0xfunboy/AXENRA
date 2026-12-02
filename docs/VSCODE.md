# VS Code integration without a second runtime

This release supplies Go-generated declarative VS Code process tasks, not a custom VSIX extension, sidebar or TypeScript extension host. That preserves the single-language application implementation while allowing invocation from existing local and Remote-SSH windows. It is a deliberate functionality/UI difference from the previous CGPTSteroids extension and is not described as full extension parity.

## Generate and review

```sh
axenra vscode --chat ACTUAL_CHAT_ID \
  --profile desktop \
  --cli /absolute/bin/axenra \
  --out axenra.tasks.json
```

The output file is created exclusively and an existing file is never overwritten. Inspect it and merge the tasks/inputs into the intended workspace's `.vscode/tasks.json`. The generated file contains no bearer token, private key, cookie or password. The profile name is a reference to controller configuration on the task-execution host.

Six tasks are generated: wake/prepare the bound chat, send a user-entered goal, send a reviewed immutable request file, watch an existing request, focus the native ChatGPT window and list conversations. The task type is `process`; the user prompt is an argument, not interpolated shell syntax. For sensitive or repeatable automation, use the reviewed request-file path rather than retaining prompt text in task history.

## Local window

For a local workspace and local controller, install the executable on the local computer and use its local profile or default data directory. Wake prepares the selected existing chat. It does not automatically add the currently open VS Code folder to the chat's permissions. Register/bind that root explicitly before using tools.

## Remote-SSH window

Tasks in a Remote-SSH workspace run on the remote task host. Its `localhost`, filesystem and PATH are not the desktop's. Install the Go CLI where the task actually runs and configure an explicit profile back to the desktop controller. The profile must name the correct remote CLI/data/identity or a properly scoped loopback forward.

A desktop-to-server connection is not automatically reversible. The return route must be provided and authorized; do not expose the desktop control port publicly. Generated tasks cannot solve missing network reachability or an unavailable graphical login by themselves.

## Permission and trust model

Treat `.vscode/tasks.json` as executable workspace configuration. Review tasks from untrusted repositories before running them. AXENRA's generator never silently installs into a workspace, sends the current selection without confirmation or searches other conversations by title.

Importing VS Code's SSH preferences is independent of these tasks. The SSH importer reads eligible user settings to discover the OpenSSH configuration/binary; it does not import VS Code server credentials or register a hidden extension.

## Current boundary

There is no automatic selected-code attachment command, chat tree view, embedded editor contribution or custom command-palette extension package in this Go-only delivery. The task entry points provide explicit, usable conversation control, while the AXENRA control room supplies browsing/editing and approvals. A future native VS Code extension would necessarily include that editor's extension-language adapter and must be presented as such rather than mislabelled pure Go.
