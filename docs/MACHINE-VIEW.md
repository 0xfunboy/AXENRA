# Machine inventory and dedicated desktop view

## Inventory does not execute anything

Machines lists the local controller, configured SSH hosts and explicitly bound desktop endpoints. Local facts include OS/architecture, logical CPU count and **Go process heap**, not total host RAM or fabricated system utilization. Remote entries show configured/connection state and an explicit lack of full remote telemetry. Opening or refreshing this pane does not start a browser, connect an SSH host or scan arbitrary ports. SSH connection remains a deliberate action.

This release does not install a Linux desktop, create a VM/container, discover the user's physical screen, provide native accessibility tools or authorize ChatGPT to type into the desktop. It adds an opt-in **human** RFB viewer to the existing protected desktop-broker foundation.

## Provide a dedicated endpoint

Configure and secure an RFB 3.7/3.8 server yourself, serving a dedicated desktop rather than the operator's general account session. AXENRA accepts a literal loopback address, such as `127.0.0.1:5901`, and an explicit acknowledgement that the endpoint is dedicated. That acknowledgement is not technical proof of OS isolation. DNS hostnames and non-loopback endpoints are refused.

For a remote desktop, an example private SSH forward is:

```sh
ssh -N -L 127.0.0.1:5901:127.0.0.1:5901 trusted-server-alias
```

The remote RFB server must already be listening only on remote loopback. Confirm host keys and the destination before connecting. The existing forward must be reachable from the **controller machine**, not merely from the laptop displaying a remote UI. AXENRA does not automatically create this reverse/forwarded topology or weaken SSH verification.

This client negotiates RFB None authentication only behind AXENRA's authenticated private broker and the operator-provided secure hop. Do not publish a None-auth RFB port. Servers that require other RFB security types are not supported by this minimal client; do not globally disable their security to make an unsupported deployment appear compatible.

## Bind and observe

Select a registered workspace in the desktop selector, choose **Bind endpoint**, enter the loopback address and acknowledge the isolation/security prerequisite. Binding writes reviewed configuration only. Choose **View only** to mint a one-use ticket and open the WebSocket stream. The browser must also possess its authenticated AXENRA cookie and the correct Origin. Tickets are not substitutes for administrator authentication.

The full browser path is Go/WASM → authenticated WebSocket → Go broker → existing loopback RFB endpoint. The UI decodes actual Raw framebuffer rectangles into a canvas. A connected state and update rate reflect actual frames; absence is shown as disconnected, not simulated. Hidden pages pause new framebuffer requests. Reconnect is never automatic.

## Separate human control

**Take control** requires a second explicit acknowledgement and creates a short-lived input grant. Read-only tickets cannot inject input by sending crafted RFB bytes: the server filters client messages. Pointer and keyboard messages are allowed only while the interactive grant, workspace generation, endpoint binding and human control remain current.

Taking desktop control also revokes stale browser/approval authority for the parent workspace and its tasks. Revoking viewers invalidates unused tickets and connected streams; rebinding/unbinding changes the generation. The broker rechecks revocation continuously and before input. A server-side polling interval can leave a short delay before a revoked read-only stream visibly closes, but it does not authorize subsequent input. Switching the selected desktop disconnects the current viewer.

Tickets expire after one minute and are single use. Human input grants last fifteen minutes; they are not refreshed merely by keeping the socket open. The existing stream bounds include inactivity and overall-lifetime limits. The UI refuses oversized/binary-invalid queues, stops on network errors and does not silently drop queued input to keep a connection looking healthy.

## Protocol and resource bounds

The Go decoder supports 32-bit true-color Raw encoding and DesktopSize updates. Maximum decoded dimensions are 4096 per axis with an eight-megapixel overall budget and at most 512 rectangles per update. The WebSocket adapter has a bounded receive queue and send buffering; this is not an unbounded screen recorder. Unsupported server encodings or malformed rectangles terminate the connection.

Desktop keyboard codes use X11/RFB keysyms. CSS canvas coordinates are converted to actual framebuffer coordinates; pointer-button bits are mapped explicitly. Clipboard integration, file transfer, audio and vendor resize extensions are not offered. Full-motion GPU streaming and compressed video codecs are not implemented. Raw RFB can consume significant bandwidth, so use an appropriate desktop size and a trusted low-latency network.

Disconnect is not an undo operation for a key, mouse action or process already accepted by the remote OS. This implementation does not promise recovery of arbitrary OS key state after an abrupt transport failure. An operator should verify the dedicated desktop before resuming sensitive input.

## API and test scope

`GET /v1/machines` returns passive inventory. `GET/PUT/DELETE /v1/machines/desktops` manages bindings. PUT requires `{session,address,dedicated:true}`. `POST /v1/machines/ticket` takes `{session,interactive,acknowledge}`. `POST /v1/machines/revoke` takes `{session}`. `/v1/machines/stream?ticket=...` is an authenticated WebSocket upgrade, not a general TCP proxy. All these routes remain administrator-only and are absent from public MCP.

Tests exercise the real TCP/HTTP/WebSocket/RFB route with a deterministic two-pixel server fixture, ticket replay, foreign-Origin refusal, read-only filtering, explicit input and revocation. Codec tests cover handshake, updates, keys and resource bounds. The Go/WASM UI is compiled and its inventory exercised in Chromium. The complete browser adapter against a real VNC/OS desktop, authentication topology and operating-system behavior remain **unqualified**, not inferred from the synthetic protocol fixture.
