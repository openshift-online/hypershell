# hsctl Browser Terminal - site-wide, session-authenticated hsctl in the web console

**ID prefix:** WEB-TERM

**Date:** 2026-11-24
**Status:** Draft
**Source mockups:** None approved yet. The `docs-preview` prototype branch is a visual reference only. Until an approved mockup exists, the parity checks of UIS-VER-10 do not apply; every non-parity check still applies (WEB-TERM-14).
**Related:** [`../platform/hsctl-browser-build.spec.md`](../platform/hsctl-browser-build.spec.md) (the `js/wasm` `hsctl` runtime and its bridge CLI-WASM), [`user-documentation.spec.md`](./user-documentation.spec.md) (docs pages and runbook cells WEB-UDOC), [`architecture.spec.md`](./architecture.spec.md) (session and CSRF WEB-AUTH-02/03, BFF WEB-BFF-01, storage rules WEB-DATA-02, specialized widgets WEB-UIEX-01, assets and no service worker WEB-DPLY-02, CSP WEB-SEC-01, telemetry WEB-OBS-01), [`../standards/ui/`](../standards/ui/) (UI standards), [`../platform/hsctl-repository-verification.spec.md`](../platform/hsctl-repository-verification.spec.md) (`apply` guidance for a `Repository` CLI-RVER-01), [`../platform/platform-service-accounts.spec.md`](../platform/platform-service-accounts.spec.md) (`apply` refuses `PlatformServiceAccount` PLAT-PSA-26)

## Purpose

A signed-in console user can run `hsctl` commands from any console page in a
terminal drawer, with no installation, no `hsctl login`, and no bearer token in
browser JavaScript. The terminal runs the real `hsctl` command tree, compiled to
WebAssembly ([`../platform/hsctl-browser-build.spec.md`](../platform/hsctl-browser-build.spec.md)),
in a Web Worker. Every request goes to the same-origin BFF `/api` proxy with the
console session cookie, so authentication, CSRF protection, and server-side
authorization stay exactly as they are for the rest of the console. The drawer
adds no clutter while closed, docks at the bottom or right, resizes, and shares
one history with the runbook cells of the docs pages. The terminal runs no shell,
but it accepts one here-document per command, so a user can give a manifest to
`hsctl apply -f -` with no local install.

## Requirements

### Requirement: WEB-TERM-01 -- Masthead Trigger and Global Toggle

The application masthead SHALL show one quiet icon button next to the user
identity on every console page, including docs pages. Its accessible name SHALL
be "Open hsctl terminal" while the drawer is closed and "Close hsctl terminal"
while it is open. `` Ctrl+` `` (Control and backtick) SHALL toggle the drawer from
anywhere in the console. `Esc` SHALL close the drawer when focus is inside it.
Opening SHALL move focus to the terminal input; closing SHALL return focus to the
element that had it before the drawer opened, or to the trigger.

While closed, the drawer SHALL render nothing except the trigger. When the reader
is signed out, the open drawer SHALL show only a "Log in to use the hsctl
terminal" link to `/auth/login?return_to=<current path and query>` and SHALL NOT
load the runtime. While the session store is unavailable (SEC-OIDC-16), the open
drawer SHALL show a status that says the session cannot be checked and that the
console retries automatically. It SHALL NOT show the login link, on any route,
because the session is unknown and not signed out.

#### Scenario: WEB-TERM-01.01 -- Keyboard toggle and focus return

- GIVEN a signed-in user with focus on a gateway list link
- WHEN the user presses `` Ctrl+` `` and then `Esc`
- THEN the drawer SHALL open with focus in the terminal input
- AND then close with focus back on the gateway list link

#### Scenario: WEB-TERM-01.02 -- Signed-out drawer

- GIVEN a signed-out reader on a docs page
- WHEN the reader opens the drawer
- THEN the drawer SHALL show the login link with the current docs path as `return_to`
- AND no runtime asset SHALL be requested

### Requirement: WEB-TERM-02 -- Bottom and Right Docking

The drawer SHALL use the PatternFly Drawer in inline mode (UIS-PFLY-05) and SHALL
dock at the bottom or the right. A header control labeled "Dock right" or "Dock
bottom" SHALL switch the position. A right-docked drawer SHALL place the page and
the terminal side by side so the page content reflows and stays readable, not
covered. Below the PatternFly `md` breakpoint the drawer SHALL dock at the bottom
whatever the saved position. The position SHALL be saved in `localStorage` under
a console-namespaced key; it is a non-sensitive preference (WEB-DATA-02).

#### Scenario: WEB-TERM-02.01 -- Right dock keeps the page readable

- GIVEN a signed-in user reads a runbook on a wide viewport
- WHEN the user selects Dock right
- THEN the runbook and the terminal SHALL show side by side with no overlap
- AND after a reload the drawer SHALL open docked right

### Requirement: WEB-TERM-03 -- Resizing

The drawer edge next to the page SHALL be a resize handle with
`role="separator"`, an accessible name, `aria-orientation`, `aria-valuenow`,
`aria-valuemin`, and `aria-valuemax`. Pointer drag and the arrow keys SHALL
resize the drawer; each arrow key press SHALL change the size by 24 CSS pixels.
The size SHALL be clamped to 180 CSS pixels through 70% of the viewport height
when docked at the bottom, and to 320 CSS pixels through 65% of the viewport
width when docked at the right. The size for each position SHALL be saved in
`localStorage` and SHALL be clamped again when the viewport changes.

#### Scenario: WEB-TERM-03.01 -- Keyboard resize is clamped

- GIVEN a bottom-docked drawer that is 190 CSS pixels tall
- WHEN the user focuses the handle and presses the arrow key that shrinks the drawer
- THEN the drawer SHALL become 180 CSS pixels tall, not 166
- AND `aria-valuenow` SHALL report the new size

### Requirement: WEB-TERM-04 -- Command Entry and Execution

The terminal SHALL show a prompt with one text input and a log of earlier
commands and output. `Enter` SHALL run the input line, except that a line that
opens a here-document SHALL run when its here-document is complete
(WEB-TERM-15). The line SHALL be split
into words with single quotes, double quotes, and backslash escapes, as a POSIX
shell splits words. A leading `hsctl` word SHALL be optional. The terminal SHALL
run the remaining words through the browser runtime bridge (CLI-WASM-02).
Pasted text with line breaks SHALL become one line: a backslash before a line
break SHALL continue the line, as in a POSIX shell, and any other line break
SHALL become a space. The exception is a paste whose line opens a
here-document: its following lines SHALL become here-document lines
(WEB-TERM-15). A paste SHALL NOT run the line.

The terminal SHALL NOT run a shell. When the line contains an unquoted pipe,
redirection, `;`, `&`, `$(`, or backtick, the terminal SHALL say that shell
operators are not supported and SHALL NOT run the line. The one exception is a
single here-document operator of the forms in WEB-TERM-15; every other use of
`<`, including a second here-document, `<<-`, and `<<<`, stays refused. When the first word is
neither `hsctl` nor an `hsctl` command, the terminal SHALL say that only `hsctl`
commands run here and that other programs, such as `openshell` or `kubectl`,
must run in a local terminal. `clear` SHALL clear the log.

One command SHALL run at a time. While a command runs, `Enter` SHALL NOT start
another command. Standard output and standard error SHALL render as text;
standard error SHALL be marked by a text or icon cue in addition to color. A
non-zero exit code SHALL be shown after the output.

#### Scenario: WEB-TERM-04.01 -- An hsctl command runs with the session

- GIVEN a signed-in user with the runtime loaded
- WHEN the user enters `hsctl list gateways`
- THEN the bridge SHALL receive `["list", "gateways"]`
- AND the log SHALL show the command output as text

#### Scenario: WEB-TERM-04.02 -- Shell operators are refused

- GIVEN a signed-in user with the runtime loaded
- WHEN the user enters `hsctl list gateways | grep prod`
- THEN the terminal SHALL say that shell operators are not supported
- AND the bridge SHALL NOT be called

#### Scenario: WEB-TERM-04.03 -- A copied multi-line command pastes as one line

- GIVEN a signed-in user with the runtime loaded
- WHEN the user pastes a runbook `hsctl create gateway` command whose lines end
  with a backslash
- THEN the input SHALL hold one line that splits into the same words
- AND the command SHALL NOT run until the user presses `Enter`

#### Scenario: WEB-TERM-04.04 -- A here-document keeps its line breaks

- GIVEN a signed-in user with the runtime loaded
- WHEN the user pastes `hsctl apply -f - <<'EOF'`, two manifest lines, and `EOF`
- THEN the manifest lines SHALL stay separate here-document lines and SHALL NOT be joined into the command line (WEB-TERM-15)
- AND the command SHALL NOT run until the user presses `Enter`

### Requirement: WEB-TERM-05 -- Line Editing Keys

While the terminal input has focus, the terminal SHALL handle these keys and
SHALL prevent the browser default action when the browser delivers the key event
to the page:

| Keys | Action |
|------|--------|
| `Ctrl+L` | Clear the log |
| `Ctrl+U` | Delete from the cursor to the start of the line |
| `Ctrl+K` | Delete from the cursor to the end of the line |
| `Ctrl+A` | Move the cursor to the start of the line |
| `Ctrl+E` | Move the cursor to the end of the line |
| `Ctrl+C` | With no running command, print the line followed by `^C` and clear the input; at the here-document continuation prompt, also cancel the here-document (WEB-TERM-15); with a running command, cancel it (CLI-WASM-02) |
| `Ctrl+W`, `Alt+Backspace`, `Ctrl+Backspace` | Delete the word before the cursor |
| `ArrowUp`, `ArrowDown` | Recall earlier and later commands from the in-memory history; at the here-document continuation prompt, do nothing |

At the here-document continuation prompt, the line-editing keys SHALL edit the
current here-document line only. Outside the terminal input these keys SHALL
keep their browser behavior.

#### Scenario: WEB-TERM-05.01 -- Ctrl+C cancels a running command

- GIVEN a command is running in the terminal
- WHEN the user presses `Ctrl+C`
- THEN the command SHALL be cancelled and the log SHALL say it was cancelled
- AND the prompt SHALL accept a new command

### Requirement: WEB-TERM-06 -- Tab-Close Protection

The terminal SHALL register a `beforeunload` guard only while the drawer is open
and the input has focus, the input is not empty, a here-document is being
collected or recalled (WEB-TERM-15), or a command is running. It SHALL
remove the guard as soon as none of these is true. This protects work when a
browser reserves `Ctrl+W` to close the tab.

#### Scenario: WEB-TERM-06.01 -- Guard follows the terminal state

- GIVEN the drawer is open with an empty, unfocused input and no running command
- WHEN the user starts typing in the input
- THEN the `beforeunload` guard SHALL be registered
- AND it SHALL be removed after the user clears the input, moves focus out, and no command runs

### Requirement: WEB-TERM-07 -- Shared In-Memory History

The terminal log SHALL be one chronological history of typed commands and
runbook cell runs (WEB-UDOC-05); a runbook entry SHALL be tagged `[runbook]`.
**Open in terminal** on a runbook cell SHALL open the drawer and scroll to that
entry. The log SHALL keep at most 5,000 lines; when it drops older lines, it SHALL
say so at the top. The `ArrowUp`/`ArrowDown` recall list SHALL keep at most the
500 most recent commands. A command with a here-document SHALL be one recall
entry that holds the command line and its here-document body (WEB-TERM-15).
When the here-document bodies in the recall list hold more than 4 MiB in total,
the list SHALL drop its oldest entries until they hold at most 4 MiB.

The history SHALL exist only in memory for the current page session. It SHALL
NOT be written to `localStorage`, `sessionStorage`, IndexedDB, a cache, or a URL
(WEB-DATA-02), because command output can contain one-time credentials. The
console SHALL clear the history on sign-out and when the session identity
changes. A session store outage (SEC-OIDC-16) is neither: during the outage the
console SHALL keep the history, the recall list, and a running command, and the
history SHALL show again when the session returns.

When a terminal command that sent at least one state-changing request finishes
(CLI-WASM-02), the console SHALL invalidate its cached gateway queries, so open
pages and runbook cells show the change.

#### Scenario: WEB-TERM-07.01 -- Terminal change refreshes a runbook

- GIVEN a runbook shows a gateway in Step 1
- WHEN the user deletes that gateway with `hsctl delete gateway <id> --yes` in the terminal
- THEN the console SHALL invalidate the gateway queries
- AND the runbook SHALL show the refreshed gateway state without a reload

#### Scenario: WEB-TERM-07.02 -- History is not persisted

- GIVEN the user ran commands that printed output
- WHEN browser storage, caches, and the URL are inspected
- THEN none of them SHALL contain a command or its output

#### Scenario: WEB-TERM-07.03 -- Terminal deletes a selected gateway

- GIVEN a runbook Step 1 has an existing gateway selected that the step has not run
- WHEN the user deletes that gateway in the terminal
- THEN the gateway SHALL leave the Step 1 choice
- AND Step 1 SHALL show the new gateway choice, its create command, and a Run action that creates a gateway

#### Scenario: WEB-TERM-07.04 -- Session store outage keeps the history

- GIVEN a signed-in user with terminal history and a running command
- WHEN the session resource reports the session store unavailable, and then reports the same user signed in
- THEN the terminal SHALL NOT clear the history or cancel the running command
- AND the drawer SHALL NOT offer sign-in during the outage
- AND the history SHALL show again after the session returns

### Requirement: WEB-TERM-08 -- Motion and Scrolling

Under `prefers-reduced-motion: no-preference`, each newly added log line SHALL
fade and slide in using only `opacity` and `transform: translateY` over 160
milliseconds. Lines added together SHALL use a short stagger that applies to at
most 8 lines. Existing lines SHALL keep stable keys and SHALL NOT animate again.
When the log is scrolled to the bottom, new output SHALL scroll into view with
`scrollTo({ behavior: "smooth" })`; when the user has scrolled up, the log SHALL
keep its position. Under `prefers-reduced-motion: reduce`, lines SHALL appear
without animation and scrolling SHALL be instant (UIS-A11Y-08).

#### Scenario: WEB-TERM-08.01 -- Reduced motion

- GIVEN the operating system requests reduced motion
- WHEN a command prints output
- THEN new lines SHALL appear with no animation
- AND the log SHALL scroll to the bottom instantly

### Requirement: WEB-TERM-09 -- Lazy Runtime Loading

The console SHALL request the runtime assets (the worker script, `wasm_exec.js`,
and `hsctl.wasm`, CLI-WASM-05) only when a signed-in user opens the drawer for the
first time in a page session. The initial load of any console or docs page SHALL
NOT request them. While the runtime loads, the drawer SHALL show truthful
progress, and the input SHALL NOT accept a command. When loading fails, the
drawer SHALL show a localized error and a Retry action.

#### Scenario: WEB-TERM-09.01 -- No runtime download before the drawer opens

- GIVEN a signed-in user opens `/gateways` and `/docs/runbooks/github-jira` and runs Step 1
- WHEN the network requests are inspected
- THEN no runtime asset SHALL have been requested
- AND opening the drawer SHALL request the runtime assets once

### Requirement: WEB-TERM-10 -- Worker Isolation, CSP, and Session Use

The runtime SHALL run in a dedicated Web Worker, so a long command never blocks
the page. The SPA document CSP SHALL add `worker-src 'self'` and SHALL NOT
allow WebAssembly compilation. The BFF SHALL serve the worker script with its own
CSP that allows `'self'` scripts, `'wasm-unsafe-eval'`, and `connect-src 'self'`.
No CSP SHALL allow `'unsafe-eval'` (WEB-SEC-01).

The worker SHALL send API requests only to the same-origin `/api/hypershell/`
paths, with the session cookie and without an `Authorization` header
(CLI-WASM-03). These requests SHALL pass the existing BFF CSRF check because the
browser marks them same-origin. When a request needs re-authentication, the
terminal SHALL print a localized message with a login link that uses the
current path and query as `return_to`, and SHALL NOT navigate by itself. A
request that fails while the session store is unavailable (SEC-OIDC-16) is not an
expired session: the terminal SHALL NOT print the expired-session message or the
login link for it.

#### Scenario: WEB-TERM-10.01 -- Only the worker may compile WebAssembly

- GIVEN the production BFF
- WHEN the SPA document and the worker script responses are inspected
- THEN the document CSP SHALL contain `worker-src 'self'` and SHALL NOT contain `'wasm-unsafe-eval'` or `'unsafe-eval'`
- AND the worker script CSP SHALL contain `'wasm-unsafe-eval'` and SHALL NOT contain `'unsafe-eval'`

#### Scenario: WEB-TERM-10.02 -- Expired session in the terminal

- GIVEN a signed-in user whose session can no longer be renewed
- WHEN the user runs `hsctl list gateways`
- THEN the terminal SHALL print that the session expired with a login link
- AND the page SHALL stay where it is

#### Scenario: WEB-TERM-10.03 -- Session store outage in the terminal

- GIVEN a signed-in user and a session store that is unavailable
- WHEN the user runs `hsctl list gateways` and it fails
- THEN the terminal SHALL NOT print that the session expired
- AND it SHALL NOT print a login link

### Requirement: WEB-TERM-11 -- Installable App Window

The BFF SHALL serve a web app manifest at `/manifest.webmanifest` with media type
`application/manifest+json`, without a session, because browsers request a
manifest without credentials. The manifest SHALL set `name` to `HyperShell`,
`display` to `standalone`, `start_url` to `/`, and `scope` to `/`, and SHALL
list HyperShell brand icons served from `/assets/`. The SPA document SHALL link to
the manifest, and its CSP SHALL add `manifest-src 'self'`. The console SHALL NOT
register a service worker (WEB-DPLY-02). In an installed app window, the
terminal key handling of WEB-TERM-05 SHALL apply to every key event the browser
delivers to the page.

#### Scenario: WEB-TERM-11.01 -- Public manifest without a service worker

- GIVEN a browser with no console session
- WHEN it requests `/manifest.webmanifest`
- THEN the BFF SHALL return the manifest with `display` set to `standalone`
- AND the console SHALL register no service worker

### Requirement: WEB-TERM-12 -- Accessibility and Presentation

The open drawer SHALL be a labeled, non-modal region that does not trap focus.
The log SHALL use `role="log"`, and the completion of each command, with its exit
status, SHALL be announced politely. The terminal SHALL be a text input and a log
rendered as React elements with PatternFly tokens in light and dark themes; it
SHALL NOT add a terminal emulator dependency or interpret ANSI escape sequences.
It SHALL NOT use any raw-HTML injection path. The terminal is a specialized
widget and SHALL carry the admission evidence of WEB-UIEX-01 and UIS-PFLY-06: a
documented decision, an accessibility review, and a bundle assessment.

#### Scenario: WEB-TERM-12.01 -- Output markup stays text

- GIVEN a command prints `<img src=x onerror=alert(1)>`
- WHEN the log renders the output
- THEN the log SHALL show those characters as text
- AND no element SHALL be created from the output

### Requirement: WEB-TERM-13 -- Probes, Localization, and Privacy

The terminal SHALL publish typed domain facts through the fan-out probe port
(UIS-OBS) for drawer opened and closed, runtime load succeeded or failed with its
duration, and command finished with its exit status class. A command-finished
fact SHALL name the command only by its `hsctl` command path from a bounded list
of known command paths (for example `list gateways`), or `other`. No fact SHALL
contain arguments, flag values, identifiers, here-document text, or output
(WEB-OBS-01). A command line refused before it reaches the bridge, including a
refused here-document (WEB-TERM-15), SHALL publish only a refusal reason from a
bounded list. Terminal
labels, messages, and errors SHALL be FormatJS messages (WEB-I18N-01); `hsctl`
output SHALL be shown as the runtime returns it.

#### Scenario: WEB-TERM-13.01 -- Command facts carry no arguments

- GIVEN the user runs `hsctl delete gateway 3f2a --yes`
- WHEN the command-finished fact is published
- THEN it SHALL name the command path `delete gateway` and the exit status class
- AND it SHALL NOT contain `3f2a`, the flag, or any output

### Requirement: WEB-TERM-14 -- Verification

The terminal SHALL have Storybook stories for closed, signed out, session store
unavailable, loading,
load failed, idle bottom dock, idle right dock, running command, failed command,
long output, here-document continuation prompt, and recalled here-document.

Playwright journeys against the development server with mocked session and API
responses SHALL cover the keyboard toggle, keyboard resize, the absence of
runtime requests before the drawer opens, and the here-document paste flow of
WEB-TERM-15.01. The required CI gate SHALL build the
runtime (CLI-WASM-05) and run them in Chromium with it (`HSCTL_RUNTIME_DIR` set);
the Playwright configuration SHALL also define Firefox and WebKit projects. When
a journey runs with a built runtime, it SHALL require at least one runtime
request after the drawer opens and an editable prompt, so a runtime that fails to
load fails the journey. The development server serves the worker script
unbundled as a classic script, so that script SHALL contain no `import` or
`export` statement after transpilation.

BFF tests against the production BFF application with a recording upstream API
SHALL cover a terminal command request (the session cookie authenticates it, the
upstream receives the BFF-set bearer token, and a browser-supplied
`Authorization` header never reaches the upstream) and the CSP split of
WEB-TERM-10 (only the worker script response allows WebAssembly compilation).

Journeys in Chromium, Firefox, and WebKit that run a command with a real runtime
through the built BFF and check the CSP split in each browser SHOULD be added to
CI. Until they exist, CI verifies the worker loading the runtime only in
Chromium under the development server, which sets no CSP.

When an approved mockup is added, the terminal SHALL pass the web-console
completion gate, including the parity checks of UIS-VER-10.

#### Scenario: WEB-TERM-14.01 -- Production-shaped command request

- GIVEN the production BFF application with a recording upstream API and a signed-in session
- WHEN a same-origin terminal request for `hsctl list gateways` arrives with the session cookie and a browser-supplied `Authorization` header
- THEN the upstream SHALL receive the request with the BFF-set bearer token
- AND the upstream SHALL NOT receive the browser-supplied token or the session cookie

#### Scenario: WEB-TERM-14.02 -- A built runtime must load in the journey

- GIVEN the development server serves a built runtime from `HSCTL_RUNTIME_DIR`
- WHEN the journey opens the drawer
- THEN the browser SHALL request the runtime assets
- AND the prompt SHALL become editable; the load error SHALL fail the journey

#### Scenario: WEB-TERM-14.03 -- Here-document paste journey

- GIVEN the development server with a built runtime and a mocked API
- WHEN the journey pastes an `hsctl apply -f - <<'EOF'` block with a `Repository` manifest and the line `EOF`, and presses `Enter`
- THEN the mocked API SHALL receive the `Repository` write from the manifest
- AND the log SHALL show the command block and the `apply` output

### Requirement: WEB-TERM-15 -- Here-Document Input

The terminal SHALL accept one here-document per command, so that a user can give
a manifest to `hsctl apply -f -` (CLI-WASM-04). These forms SHALL open a
here-document, outside quotes, anywhere on the command line, with or without
blanks between `<<` and the delimiter word:

| Form | Delimiter | Body |
|------|-----------|------|
| `<<'DELIM'` | The text between the single quotes | Literal |
| `<<"DELIM"` | The text between the double quotes; it SHALL NOT contain `$`, a backtick, or a backslash | Literal |
| `<<DELIM` | One unquoted word of ASCII letters, digits, and `_` | Literal; refused when it contains `$`, a backtick, or a backslash |

The delimiter SHALL NOT be empty. The here-document operator and its delimiter
word SHALL NOT be passed to `hsctl` as words. The terminal SHALL refuse, before
any request, a line with `<<-`, `<<<`, more than one here-document, or a
delimiter word that matches none of the forms above. The refusal SHALL say which
here-document forms are supported. Every other shell operator stays refused
(WEB-TERM-04).

**Continuation prompt.** When the user presses `Enter` on a line that opens a
here-document, the terminal SHALL move the line into a pending block above the
input and SHALL show a continuation prompt `>` in place of `$`. Each following
`Enter` SHALL add the input line to the pending block as one body line. A line
that is exactly the delimiter SHALL complete the here-document. The terminal
SHALL then run the command once, with the body lines as standard input
(CLI-WASM-02). The body SHALL be the body lines in order, each followed by a line
feed; a carriage return before a line feed SHALL be removed. The pending block
SHALL render as text (WEB-TERM-12). While the continuation prompt shows, the
input's accessible description SHALL say that the input collects here-document
lines, name the delimiter that ends them, and say that `Ctrl+C` cancels.

**Paste.** A paste SHALL be inserted at the cursor. When the resulting text
holds line breaks and its first line, after backslash continuations are joined
(WEB-TERM-04), opens a here-document, each following pasted line SHALL become a
body line. When the paste holds the delimiter line, the terminal SHALL put the
delimiter line in the input and SHALL run the command when the user presses
`Enter`, because a paste never runs a command (WEB-TERM-04). When the paste ends
before the delimiter line, the terminal SHALL stay at the continuation prompt. A
paste at the continuation prompt SHALL add its lines as body lines in the same
way. Line breaks at the end of a paste SHALL be ignored. When a non-empty line
follows the delimiter line in a paste, the terminal SHALL refuse the paste, keep
the input and the pending block as they were, and say that a paste holds at most
one command. A line of only blanks counts as empty. The same refusal SHALL apply
at the `$` prompt when the first pasted line opens no here-document but a later
pasted line does, because joining the lines (WEB-TERM-04) would make that
here-document part of the first command. While a command runs, a paste that would
open, extend, or end a here-document SHALL leave the input and the pending block
as they were, as `Enter` does while a command runs.

**Checks before the run.** When the here-document is complete, and before the
terminal calls the bridge, the terminal SHALL refuse an unquoted here-document
(`<<DELIM`) whose body contains `$`, a backtick, or a backslash, because a POSIX
shell expands those characters and the terminal does not. The refusal SHALL tell
the user to quote the delimiter. The body SHALL be at most 256 KiB, counted as
UTF-8 bytes. As soon as the collected body is larger, the terminal SHALL discard
the pending block, say that the here-document is larger than 256 KiB, and return
to the `$` prompt. The recall list SHALL keep the command line of a discarded
here-document, without its body (WEB-TERM-07). A refused here-document SHALL send
no request and SHALL NOT call the bridge.

**Cancel.** `Ctrl+C` at the continuation prompt SHALL move the pending block and
the input line to the log followed by `^C`, discard the here-document, return to
the `$` prompt, and send nothing.

**Log and recall.** When the command runs, the log SHALL show the command line,
each body line, and the delimiter line as one command entry, before the output.
The recall list SHALL hold the command as one entry (WEB-TERM-07). Recalling that
entry SHALL put the command line in the input and SHALL show the body and the
delimiter line as a pending block above it. When the user presses `Enter` and the
line still opens one here-document with the same delimiter word, the terminal
SHALL run the command with the recalled body, after the checks above, and SHALL
NOT collect the lines again. When the line no longer opens a here-document with
that delimiter word, the terminal SHALL discard the recalled body and handle the
line as typed. Recalling another entry or clearing the input with `Ctrl+C` SHALL
discard the recalled body.

The browser module decides which commands read standard input. A non-empty
here-document on any command other than `apply -f -` fails there with no request
(CLI-WASM-04). An empty here-document gives no standard input, as in a POSIX
shell.

#### Scenario: WEB-TERM-15.01 -- A pasted block runs as one command

- GIVEN a signed-in user with the runtime loaded
- WHEN the user pastes `hsctl apply -f - <<'EOF'`, the lines of a `Repository` manifest, and `EOF`
- THEN the terminal SHALL show the command line and the manifest lines in the pending block, and `EOF` in the input
- AND no bridge call SHALL be made until the user presses `Enter`
- AND after `Enter` the bridge SHALL receive `["apply", "-f", "-"]` and the manifest lines as standard input, each followed by a line feed
- AND the log SHALL show the `apply` output with the verification guidance of CLI-RVER-01

#### Scenario: WEB-TERM-15.02 -- A typed block runs after the delimiter line

- GIVEN a signed-in user with the runtime loaded
- WHEN the user types `apply -f - <<EOF` and presses `Enter`
- THEN the prompt SHALL change to `>` and the input's accessible description SHALL name `EOF`
- AND WHEN the user types two manifest lines, each followed by `Enter`
- THEN no bridge call SHALL be made
- AND WHEN the user types `EOF` and presses `Enter`
- THEN the bridge SHALL be called once with the two lines as standard input

#### Scenario: WEB-TERM-15.03 -- An unquoted body with expansion characters is refused

- GIVEN a signed-in user with the runtime loaded
- WHEN the user enters `hsctl apply -f - <<EOF`, a body line `name: $NAME`, and `EOF`
- THEN the terminal SHALL say to quote the delimiter
- AND the bridge SHALL NOT be called
- AND WHEN the user enters the same command with `<<'EOF'`
- THEN the bridge SHALL receive the body line `name: $NAME` unchanged

#### Scenario: WEB-TERM-15.04 -- Unsupported here-document forms are refused

- GIVEN a signed-in user with the runtime loaded
- WHEN the user enters `hsctl apply -f - <<-EOF`, `hsctl apply -f - <<A <<B`, or `hsctl apply -f - <<<x`
- THEN the terminal SHALL say which here-document forms are supported
- AND the terminal SHALL NOT show the continuation prompt
- AND the bridge SHALL NOT be called

#### Scenario: WEB-TERM-15.05 -- An oversized body is refused

- GIVEN a signed-in user at the continuation prompt of `apply -f - <<'EOF'`
- WHEN the user pastes body lines that hold more than 256 KiB
- THEN the terminal SHALL say that the here-document is larger than 256 KiB and return to the `$` prompt
- AND the bridge SHALL NOT be called

#### Scenario: WEB-TERM-15.06 -- Ctrl+C cancels the here-document

- GIVEN a signed-in user at the continuation prompt with one body line collected
- WHEN the user presses `Ctrl+C`
- THEN the log SHALL show the command line and the body line followed by `^C`
- AND the prompt SHALL return to `$`
- AND the bridge SHALL NOT be called

#### Scenario: WEB-TERM-15.07 -- Recall gives back the whole block

- GIVEN the user ran `apply -f - <<'EOF'` with a two-line body
- WHEN the user presses `ArrowUp`
- THEN the input SHALL hold `apply -f - <<'EOF'` and the pending block SHALL show the two body lines and `EOF`
- AND WHEN the user presses `Enter`
- THEN the bridge SHALL receive the same arguments and the same body

#### Scenario: WEB-TERM-15.08 -- A paste with a second command is refused

- GIVEN a signed-in user with the runtime loaded
- WHEN the user pastes `apply -f - <<'EOF'`, one body line, `EOF`, and `hsctl list gateways`
- THEN the terminal SHALL say that a paste holds at most one command
- AND the input and the pending block SHALL stay as they were before the paste

#### Scenario: WEB-TERM-15.09 -- A later here-document in a paste is refused

- GIVEN a signed-in user at the `$` prompt with the runtime loaded
- WHEN the user pastes `hsctl list gateways`, then `apply -f - <<'EOF'`, one body line, and `EOF`
- THEN the terminal SHALL say that a paste holds at most one command
- AND the input SHALL stay as it was before the paste
- AND the bridge SHALL NOT be called
