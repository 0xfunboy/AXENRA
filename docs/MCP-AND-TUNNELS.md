# MCP and tools-only publishing

## Two listeners, two authority levels

The normal controller uses admin/UI loopback `127.0.0.1:7331` and a separate tools-only loopback listener `127.0.0.1:7332`. Both accept explicit alternative loopback ports. Only the tools listener may be placed behind a public HTTPS reverse proxy or tunnel. Forwarding the admin listener to the Internet is unsupported and dangerous.

The public handler accepts the exact secret-capability MCP path and denies admin routes, the web UI, invalid paths and browser Origin requests. Its credential selects an existing chat/workspace scope; it cannot change configuration, mint grants or approve its own pending action. MCP session ownership is bound to the credential that established it.

## Stable connector creation

From the UI choose MCP connector for the bound chat, or use the API:

```json
{"chatId":"ACTUAL_CHAT_ID","label":"Reviewed project tools","baseUrl":"https://tools.example.com"}
```

POST this to `/v1/connectors`. The returned URL is a secret equivalent to a bearer token and is stored in a private connector file. It persists across restarts until revoked. Do not place it in a public README, Git remote, screenshot, analytics event or shared access log. Configure reverse-proxy logging accordingly.

Add that connector through the ordinary ChatGPT account flow and enable it in the intended conversation. The result explicitly says `configuredInChatGPT:false` because URL creation cannot prove the external account accepted it. Account availability and native approval remain outside AXENRA's authority. No alternate model backend is substituted if connector enrollment is unavailable.

The capability restricts server-side sessions but does not cryptographically authenticate the actual ChatGPT conversation ID. Anyone holding the URL can attempt to use its allowed tools from another MCP client; protect and revoke it accordingly.

## Named tunnel manager

The optional Go manager launches an explicitly selected local cloudflared binary with a previously created locally managed named tunnel and an existing DNS route. It does not log into Cloudflare, create an account, allocate DNS records or download executables automatically.

Preview includes the exact executable, existing credentials file, DNS hostname, current tools-listener address, generated ingress and digest. Apply only succeeds for those reviewed inputs. The credentials are copied into private state. The generated ingress routes the exact hostname to the tools-only loopback listener and ends with a 404 rule; it never takes the admin/UI address from a web client.

On start, executable bytes, credentials and generated configuration must still match the reviewed digest. Changed binary, credential file or listener port requires another review. AutoStart is an explicit option. The controller boot and `/v1/ensure` may restart only that already approved auto-start configuration. A non-auto-start tunnel stays stopped until the user starts it.

A running child PID is not DNS propagation, HTTPS validation or successful MCP use. Status continues to report public reachability as not verified. Logs are bounded, but still treat them as sensitive because an external executable may print operational data.

Quick anonymous tunnels are not selected as an automatic production fallback. An external reverse proxy is also possible, provided it forwards only the tools handler and retains appropriate TLS, logging, timeout and access policies.

## Scope, control and approval

A connector records primary and additional allowed sessions and their definition digests. Removing a session, changing its definition or altering the chat's scope invalidates old scope checks. Recreate the connector after a reviewed scope change rather than mutating a live capability into broader authority.

The tool router checks ownership before execution. Modifying operations require a single-action human approval, with a time limit and cancellation behavior. After approval, ownership is checked again so a stale approval cannot override a human takeover. A browser tool cannot select the private ChatGPT browser's target or interact with the controller's approval UI.

`workspace-targets` and `workspace-call` are explicit multi-root helpers, not a way to use any host in the configuration. The catalog declares argument schemas and read-only annotations. The approval boundary additionally treats combined read/write project operations conservatively.

## End-to-end acceptance procedure

Start with one disposable read-only local root. Verify the expected controller ID and tools port. Configure HTTPS and test that `/v1/health` and `/` are unavailable on the public tools endpoint. Enroll the connector in the real ordinary conversation and perform one recognizable file read. Then approve a harmless edit on a disposable file and verify actual bytes and permissions. Revoke the connector and confirm subsequent use fails.

Repeat on one pinned remote root; then test changed remote identity, changed workspace definition, expired login, expired approval, tunnel loss and an ambiguous browser dispatch. Keep the resulting account/browser/version evidence in the release qualification record. These real-account/public-network steps were not executed in the packaged build environment.
