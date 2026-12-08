<p align="center">
  <img src="assets/logo.png" alt="OpenIDEA Discord Rich Presence" width="200"/>
</p>
<h1 align="center">OpenIDEA Discord Rich Presence</h1>

<p align="center">
  A fast, lightweight, and privacy-conscious Discord Rich Presence plugin for <a href="https://github.com/l0ng-ai/openidea">OpenIDEA</a>. Automatically displays your active project, file details, language icons, Git branch, and elapsed session timer on your Discord profile — 100% natively in WebAssembly with zero external daemons!
</p>

<p align="center">
  <img src="https://img.shields.io/badge/OpenIDEA-%5E1.21-orange" alt="OpenIDEA Engine"/>
  <img src="https://img.shields.io/badge/license-Apache--2.0-blue.svg" alt="License"/>
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go" alt="Go"/>
  <img src="https://img.shields.io/badge/WebAssembly-Component%20Model-654FF0?logo=webassembly" alt="WebAssembly Component Model"/>
</p>

---

## Features

- **1-Click Native Presence (Zero Daemon Setup):** Runs 100% inside OpenIDEA as an idiomatic WebAssembly Component Model plugin (`wasip2`). No external companion daemons, background binaries, or `$PATH` management required.
- **Event-Driven & Instant Sync:** Updates presence seamlessly on editor focus, file navigation, VCS branch changes, and IDE settings adjustments.
- **Ultra-Lightweight Footprint:** Sandboxed WebAssembly execution with minimal memory usage and **0.0% idle CPU**.
- **Exhaustive Language & File Recognition:** Parity with 250+ language definitions covering over **475 file extensions** (including composite extensions like `.tar.gz`, `.ng.html`, `.component.ts`, `.spec.js`) and **175+ exact file manifests and modern tooling configs** (`Dockerfile`, `Cargo.toml`, `next.config.js`, `vite.config.ts`, `tailwind.config.js`, etc.).
- **6 Rich Icon Themes:**
  - **Material** (default)
  - **Classic**
  - **Atom**
  - **Catppuccin Mocha**
  - **Catppuccin Latte**
  - **Flat**
- **Interactive Status Bar Widget:** Real-time connection feedback with 1-click toggle directly from OpenIDEA's bottom bar (`● Discord` / `○ Discord (Paused)` / `✕ Discord (Disconnected)` / `◌ Discord (Off)`).
- **Customizable Presence Content & Free-Form Templates:** Use free-form text templates (`{file}`, `{project}`, `{branch}`, `{language}`) for active editing and idle lines with smart punctuation cleanup, custom button links, and configurable session hiatus handling.
- **Accurate Inactivity & AFK Detection (API 1.21):** Uses OpenIDEA's window-scoped one-shot timers (`events.schedule`) so active presence never drops at OpenIDEA's 5-minute reclaim boundary when AFK detection is disabled or set to *Keep Current Status*, while custom inactivity timeouts fire on the exact configured minute. Settled cursor activity (`caret-moved`, coordinates only — never file contents) keeps your status active while typing or reading inside a single file. See [Idle & AFK behavior](#idle--afk-behavior).
- **Privacy & Security First:**
  - **Privacy Mode:** Completely obfuscates file, project, and branch names from Discord with a single toggle.
  - **Sensitive File Protection:** Automatic sanitization of `.env`, private keys, secrets, and credential files.
  - **No Outbound Internet Traffic:** Only communicates locally with your desktop Discord client over local IPC sockets.
  - **Optional Buttons:** Choose whether to expose your public Git repository or IDE download link on Discord.

---

## Installation & Quickstart

### 1-Click Install

1. Make sure the **Discord desktop app** is running on your machine.
2. In OpenIDEA, open **Settings › Plugins**.
3. Install **Discord Rich Presence** directly from the OpenIDEA Plugin Marketplace, or choose **Install Plugin from Disk...** and select `cunha.discord-rpc-<VERSION>.oiplugin`.
4. Allow the requested capabilities (`ipc:...`, `editor.read`, `project.read`, `vcs.read`).
5. **Done!** Rich Presence activates immediately, and the status bar displays **`● Discord`**.

---

## Supported Platforms & IPC Transports

The plugin connects natively to local Discord IPC sockets across all major desktop environments:

| Platform | Discord IPC Transport |
| --- | --- |
| **Linux (Native)** | Unix domain sockets (`$XDG_RUNTIME_DIR/discord-ipc-N`, `/tmp/discord-ipc-N`) |
| **Linux (Flatpak / Snap / Vesktop)** | Portals and sandboxed paths (`$XDG_RUNTIME_DIR/app/com.discordapp.Discord/`, `snap.discord/`, `dev.vencord.Vesktop/`, etc.) |
| **macOS** | Unix domain sockets (`$TMPDIR/discord-ipc-N`, `/tmp/discord-ipc-N`) |
| **Windows** | Windows Named Pipes (`\\.\pipe\discord-ipc-N`) |

---

## Data Flow & Privacy Disclosure

Transparency is paramount. Here is how data flows through the plugin:

```
[OpenIDEA Editor]
       │
       ▼ (1) IDE Events (Active file path, project root, git branch, settings)
[WASM Component] (wasm32-wasip2 / componentize-go)
       │
       ├─► (2) In-Memory Sanitization & Privacy Filter
       │
       ▼ (3) Sandboxed Local IPC Handshake & SET_ACTIVITY payload
[Discord Desktop Client] (Local IPC Socket / Named Pipe)
```

1. **What the plugin inspects locally:**
   - Active file relative and absolute paths (for language detection and tab switching).
   - Project directory path, plus Git branch and public remote URL reported by OpenIDEA's `vcs.read` (no `.git` files are read directly).
   - User settings (theme, privacy toggle, format preferences).

2. **What the plugin sanitizes:**
   - **Privacy Mode:** When enabled, replaces project and file names with generic descriptions (`Working on a project`).
   - **Sensitive File Filter:** Automatically redacts `.env`, certificates, private keys, passwords, credentials, and virtual IDE buffers (`{diff}`, `{terminal}`).
   - **Git Credentials Protection:** Strips any username/password tokens from repository remote URLs before formatting buttons.
   - **No Outbound Network Access:** Opens no network listeners and makes zero HTTP requests. It connects exclusively to the local Discord client.

3. **What is sent to Discord:**
   - Details text (e.g. `Project Name (main)`).
   - State text (e.g. `Editing main.go`).
   - Asset keys (Discord CDN icon identifiers for OpenIDEA and programming languages).
   - Timestamps (session start time or file open time).
   - Public Git repository URL button (if Git remote is public and enabled in settings).

---

## Capabilities & Permissions

In compliance with OpenIDEA's extension security model, this plugin requests the following capabilities in `plugin.toml`:

| Capability | Purpose |
| --- | --- |
| `project.read` | Reads the current project root path to detect project names and determine Git repository status. |
| `editor.read` | Reads the active file path to determine file names, language icons, and editing status. |
| `vcs.read` | Reads version control status to detect current Git branch. |
| `events` | Subscribes to IDE lifecycle events (`editor-focused`, `file-opened`, `file-saved`, `caret-moved`, `vcs-changed`, `settings-changed`, `project-closed`) for reactive presence updates and accurate AFK tracking (cursor coordinates only; file contents are never read). |
| `storage` | Stores activity timestamps, the user's settings snapshot (so Privacy Mode and other choices survive a host reclaim), and the last working Discord socket. |
| `ipc:*` | Sandboxed local socket access to connect to the Discord desktop client (`discord-ipc-N`). OpenIDEA classifies `ipc:` as High risk (it is local socket access), but **no `process:` execution capability is requested**. |

---

## Idle & AFK behavior

OpenIDEA reclaims an inactive plugin instance after 5 minutes without delivered events (`Limits::default().idle_timeout = 300s`). Starting in **v0.5.0** (OpenIDEA `0.1.58+`, Plugin API `^1.21`), the plugin uses window-scoped one-shot timers (`events.schedule` / `events.cancel-schedule`) to manage presence lifecycles accurately and responsibly:

- **No unwanted 5-minute disconnects:** When AFK detection is disabled (`Detect Inactivity = false` or `Inactivity Timeout = 0`) or `Status When Inactive` is set to **Keep Current Status**, the plugin arms a lightweight 4-minute keepalive timer bound to the active project window so OpenIDEA keeps the IPC connection alive while you work.
- **Exact custom AFK timeouts:** Whether your timeout is shorter than 5 minutes (e.g., 2 minutes) or longer (e.g., 15 minutes), the plugin steps cleanly within the 4-minute window and transitions to **Show Idling** or **Hide Presence** on the exact configured minute.
- **No false AFK while editing a single file:** Settled `caret-moved` events (path and cursor coordinates only — zero file contents) refresh the activity clock (throttled to every 15 seconds while active) so typing or navigating inside one file never marks you AFK, and moving the caret recovers immediately upon return.
- **Zero wasted resources when inactive:** Whenever presence is paused, disabled, hidden due to AFK (**Hide Presence**), or when the active project closes (`project-closed`), the plugin immediately cancels its timer (`events.cancel-schedule`), clears the closed project's persisted session start (so reopening starts fresh from `00:00` and separate projects never share elapsed time), and lets OpenIDEA reclaim the idle instance cleanly.
- **Strict project-scoped privacy:** Timers are only scheduled from window-scoped events/commands (never from windowless `activate()`), so every timer tick carries the exact project context (`workspace_root`). Privacy Mode, sensitive-file redaction, and per-project isolation remain strictly enforced across multi-project switches and reactivations.

---

## Configuration

Access settings anytime in OpenIDEA under **Settings › Plugins › Discord Rich Presence**:

- **General:**
  - `Show my activity on Discord` (`enabled`): Global master toggle to show/hide presence on Discord.
- **Presence Content:**
  - `First line while editing` (`details`): Free-form string template. Placeholders: `{file}`, `{language}`, `{project}`, `{branch}` (default: `Editing {file}`).
  - `Second line while editing` (`state`): Free-form string template. Placeholders: `{file}`, `{language}`, `{project}`, `{branch}` (default: `{project} ({branch})`).
  - `First line with no file open` (`idleDetails`): Placeholders: `{project}`, `{branch}` (default: `Browsing {project}`).
  - `Second line with no file open` (`idleState`): Placeholders: `{project}`, `{branch}` (default: empty).
  - `Prefix Files with 'Editing'` (`prefixReadingEditing`): Automatically prefix file names with 'Editing ' if `{file}` is used.
  - `Elapsed Time Counter` (`timeMode`): Display `Project Time`, `File Open Time`, or `None`.
- **Idle State:**
  - `Idle line` (`idleText`): Shown on Discord when idle. Placeholders: `{project}`, `{branch}` (default: `Idle in {project}`).
  - `Detect Inactivity (AFK)` (`detectIdle`): Automatically updates presence when away from the keyboard.
  - `Inactivity Timeout (Minutes)` (`idleTimeoutMins`): Minutes of inactivity before switching to idle state (default: `5`).
  - `Status When Inactive` (`whileIdle`): Choose between `Show Idling`, `Keep Current Status`, or `Hide Presence`.
  - `Reset Timer on Return` (`resetOpenTimeOnReturn`): Reset session timer upon returning from idle.
  - `Session Inactivity Timeout (Minutes)` (`sessionTimeoutMins`): Minutes of inactivity after which a new session timer starts (default: `30`).
- **Appearance & Themes:**
  - `OpenIDEA Logo` (`ideLogo`): Choose between the `New` official OpenIDEA logo (default) or the `Legacy` logo on Discord Rich Presence.
  - `IDE Badge Icon Theme` (`applicationTheme`): Theme for the OpenIDEA badge icon (`Material`, `Classic`, `Atom`, `Catppuccin Mocha`, `Catppuccin Latte`, `Flat`).
  - `File Language Icon Theme` (`languageTheme`): Theme for programming languages and file extensions.
- **Privacy & Buttons:**
  - `Privacy Mode` (`privacyMode`): Obfuscates file names and projects entirely.
  - `Hide files that may hold secrets` (`hideSensitiveFiles`): Redacts `.env`, private keys, secrets, and credentials (with exemptions for sharable files like `.env.example`).
  - `Show 'View Repository' Button` (`showGitButton`): Links your Discord status to your GitHub/GitLab repository.
  - `Show 'Get OpenIDEA' Button` (`showIDEButton`): Adds a button linking to OpenIDEA.
  - `Custom Button Label` (`customButtonLabel`): Custom button text (up to 32 characters).
  - `Custom Button Link` (`customButtonUrl`): HTTPS URL for your custom button.

---

## Commands & Shortcuts

OpenIDEA Command Palette (`Ctrl+Shift+P` / `Cmd+Shift+P`):

- **Discord RPC: Toggle Presence** (`discord-rpc.toggle`): Pause or resume presence instantly (also accessible by clicking the status bar item).
- **Discord RPC: Reconnect** (`discord-rpc.reconnect`): Re-establishes connection with the Discord desktop client.
- **Discord RPC: About** (`discord-rpc.install-help`): Displays plugin information and link to documentation.

---

## Issues & Contributing

Found a bug, having connection issues, or want support for a new programming language or icon theme?

- **Bug Reports:** Open an issue using our [Bug Report template](https://github.com/MathCunha16/OpenIDEA-Discord-RCP/issues/new?template=bug_report.yml).
- **Feature Requests:** Suggest new languages, themes, or capabilities via the [Feature Request template](https://github.com/MathCunha16/OpenIDEA-Discord-RCP/issues/new?template=feature_request.yml).
- **Contributions:** Check out our [Contributing Guidelines](CONTRIBUTING.md) to learn how to build, test, and submit pull requests.

---

## Acknowledgements

- Icon themes and language definition mappings inspired by the community work in the [JetBrains Discord Integration](https://github.com/Azn9/JetBrains-Discord-Integration) ecosystem.

---

## License

This project is licensed under the [Apache License 2.0](LICENSE).

---

<div align="center">

Made with ❤️ by [**Matheus Cunha**](https://github.com/MathCunha16)

⭐ **If you find this project useful, please consider leaving a star on GitHub!**  
Your support helps keep the project active, motivates continued maintenance, and ensures new features and language icons keep coming!

</div>
