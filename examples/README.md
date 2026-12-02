# Reviewed-input examples

These files are templates, not configuration applied during installation. Replace every placeholder, use a disposable authorized root and retain the actual generated chat ID/revision. No secrets are included.

`workspace.json` registers a read-only folder. `file-read.json` requests one root-relative file. `request.json` is an immutable one-time chat input; retain its ID for retries. `named-tunnel.json` only previews an existing locally managed tunnel. Apply requires the digest from the returned preview; it must not be guessed or omitted.

Use `axenra api --method POST --path ROUTE --request-file FILE` for reviewed API inputs and `axenra chat send --request-file request.json` for an actual user-authorized message. Merely extracting the ZIP or reading an example never contacts your account or servers.
