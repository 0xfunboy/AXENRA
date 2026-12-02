# AXENRA identity and interface guide

## Product identity

**AXENRA** is the working product name. The intended association is a clear axis of control across a conversation, browsers and machines. It is not presented as a registered trademark or as an available domain/package name. Conduct appropriate name and licensing clearance before commercial distribution.

Tagline: **Your conversation. Your machines. Your control.**

Executable and data slug: `axenra`. Module: `axenra.local/app`. Application ID: `io.axenra.go`. Display version: `1.1.0-rc.1`. The public UI must not call itself the names of its source/reference projects. Historical data/header aliases and legal provenance remain intentionally identifiable in migration and notices.

## Visual system

The original geometric A mark combines an amber ascending form and an ice-blue horizontal guide. Files are `brand/mark.svg`, `brand/favicon.svg` and `brand/wordmark.svg`. No previous product mark, illustration, stock photograph, downloaded font or reference-project asset is shipped as the new identity.

Colors: background `#0b0f14`; raised panel `#10161e`; divider `#25303c`; text `#e9ecef`; muted text `#8998a8`; primary amber `#f2b46d`; contextual ice `#94cad8`. Amber marks user actions and attention. Blue identifies context/observation. A verified indicator is backed by evidence, never a decorative default success state. Red/error text must remain legible and accompanied by plain-language detail.

Typography uses installed system sans-serif fonts for content and the system monospace stack for context, timestamps, hashes and technical facts. No font files are redistributed. Controls use compact spacing, small corners and clear separators rather than oversized rounded cards. The browser background uses CSS dots, not a heavy decorative image.

## Information architecture

Persistent regions are workspace/conversation/SSH navigation, central Browser/Tasks/Files/Machines/Projects/Commands/Evidence, and the ChatGPT delivery panel. Advanced JSON/tool controls remain accessible but should not dominate normal operation. Task creation and desktop binding have structured forms and in-dialog errors. Changing an explorer selection must not silently retarget an open file or a bound conversation.

The chat label is **CHATGPT WEB**, never the name of an imaginary active API provider. Existing website history is not represented as fully imported. Empty panes explain what is missing rather than using fake data. Machine telemetry labels distinguish Go process memory from total machine utilization. Browser frames are labelled sampled; dedicated RFB pixels are labelled as an actual stream. No "live" or "verified" badge appears solely because an animation is running.

## Responsive and accessibility behavior

The desktop layout prioritizes a three-column workbench. At narrower widths, the chat moves below the operational surface; small-screen controls stack rather than making the whole document horizontally overflow. Keyboard focus is visible. Core inputs have labels, status messages use live/status roles and dialogs expose actionable validation errors. English is the complete documentation and principal interface language. The inherited language toggle translates selected common labels only; this release does not claim full Italian localization or a formal accessibility certification.

The screenshots in `docs/screenshots/` come from the real Go/WASM/Chromium acceptance harness. Their task page is explicitly labelled as a local synthetic fixture. Do not reuse those images in marketing with captions claiming live user-account or server operation.
