# User Documentation - public docs, executable runbooks, and refusal help in the web console

**ID prefix:** WEB-UDOC

**Date:** 2026-11-24
**Status:** Draft
**Source mockups:** None approved yet. The `docs-preview` prototype branch is a visual reference only and is not an approved mockup. Until approved mockups exist under `specs/web-console/mockups/docs/`, the mockup-to-production parity checks of UIS-VER-10 do not apply to these pages; every non-parity check still applies (WEB-UDOC-13).
**Related:** [`architecture.spec.md`](./architecture.spec.md) (routing WEB-ARCH-01, BFF WEB-BFF-01, session WEB-AUTH-02/03, runtime configuration WEB-DPLY-02, CSP WEB-SEC-01, connection commands WEB-UIEX-03/05), [`hsctl-browser-terminal.spec.md`](./hsctl-browser-terminal.spec.md) (site-wide `hsctl` terminal WEB-TERM), [`homepage.spec.md`](./homepage.spec.md) (route registry WEB-HOME-02, support channel WEB-HOME-09, Quick create placement and name generation WEB-HOME-12/13), [`gateway-provision-placement.spec.md`](./gateway-provision-placement.spec.md) (placement intent and availability WEB-PLC-01/04/07), [`platform-policy-admin.spec.md`](./platform-policy-admin.spec.md) (documentation link suggestion WEB-PADM-13), [`../platform/platform-gateway-policy.spec.md`](../platform/platform-gateway-policy.spec.md) (denial text and `documentationUrl` PLAT-PGP-14, fleet defaults PLAT-PGP-04/08), [`../platform/hsctl-release.spec.md`](../platform/hsctl-release.spec.md) (release assets and `SHA256SUMS` CLI-REL-01/03), [`../platform/hsctl-placement.spec.md`](../platform/hsctl-placement.spec.md) (CLI placement flags CLI-PLC), [`../standards/ui/`](../standards/ui/) (UI standards)

## Purpose

The web console hosts a small, calm user documentation section under `/docs`.
It serves two kinds of reader. The first reader wants to finish a task, such as
creating a sandbox that reaches GitHub and Jira, or internal Red Hat GitLab and
Jira over the Red Hat VPN. Runbooks guide this reader one step at a time. A
HyperShell step runs directly in the page, like a notebook cell, and its result
fills in the OpenShell commands of the later steps. The second reader arrives
from a link, often in a refusal message printed by the OpenShell CLI, and needs a
plain answer without first signing in. Docs pages therefore render for signed-out
readers, while every HyperShell API request keeps its full authentication,
CSRF protection, and authorization.

The section also contains an `hsctl` installation guide and an article that
explains the two authentication modes of a managed sandbox service
(WEB-UDOC-14). Signed-in readers can
open the site-wide browser `hsctl` terminal from any page
([`hsctl-browser-terminal.spec.md`](./hsctl-browser-terminal.spec.md)).

## Requirements

### Requirement: WEB-UDOC-01 -- Docs Routes and Route Contract

The web console SHALL declare these docs routes in the internal route registry
(WEB-HOME-02) and in the shared browser and BFF route contract
(`components/web-console/route-contract.json`, WEB-BFF-01):

| Route | Page |
|-------|------|
| `/docs` | Docs home |
| `/docs/runbooks/github-jira` | GitHub and Jira sandbox runbook |
| `/docs/runbooks/gitlab-jira` | GitLab and Jira sandbox runbook |
| `/docs/cli/install-hsctl` | Install `hsctl` |
| `/docs/refusals/resource-limits` | Resource limit refusal help |
| `/docs/services/authentication` | Sandbox service authentication (WEB-UDOC-14) |

`/docs/` SHALL render the docs home, the same as `/docs`. Each docs route SHALL
be a lazily loaded route module, so code used only by docs pages loads only when
a docs route is visited and adds no bytes to the route bundle of `/gateways` or
of any other non-docs route. Direct navigation and refresh of every docs route
SHALL return the SPA document (WEB-ARCH-01). A path under `/docs/` that is not a
declared route SHALL receive the same response as any other undeclared path.

#### Scenario: WEB-UDOC-01.01 -- Direct navigation to a docs route

- GIVEN the production BFF serves the built console
- WHEN a browser requests `/docs/cli/install-hsctl` directly
- THEN the BFF SHALL return the SPA document
- AND React Router SHALL render the Install `hsctl` page

#### Scenario: WEB-UDOC-01.02 -- Docs code stays out of other route bundles

- GIVEN a production build
- WHEN the route chunks loaded by `/gateways` are inspected
- THEN they SHALL contain no module that only docs routes import

### Requirement: WEB-UDOC-02 -- Public Docs Navigation at the BFF

When OIDC authentication is configured, the BFF SHALL return the SPA document
for a `GET` navigation to a declared docs route (WEB-UDOC-01) without a session
and without a redirect to `/auth/login`. A `HEAD` request to a declared docs
route SHALL get the same status and headers without a body, so link checkers see
the page as present. The public set SHALL be exactly the
declared docs routes, matched on the normalized request path, plus the public
web app manifest (WEB-TERM-11). Every other application route SHALL keep its
current sign-in redirect and role checks.

This exception covers only the SPA document. The `/api/*` proxy SHALL keep
requiring a session, CSRF protection (WEB-AUTH-02), and server-side
authorization for every request, whether or not the request comes from a docs
page. The SPA document SHALL stay identical for signed-in and signed-out
requests, so a public docs navigation discloses no protected data. The runtime
configuration in the document (the API version, the web console version, and the
build time) is build information and not protected data, so a signed-out reader
MAY see it.

#### Scenario: WEB-UDOC-02.01 -- Signed-out reader opens a refusal link

- GIVEN a browser with no console session
- WHEN it requests `/docs/refusals/resource-limits?policy=sandbox-cpu-limit`
- THEN the BFF SHALL return `200` with the SPA document
- AND it SHALL NOT redirect to `/auth/login`

#### Scenario: WEB-UDOC-02.02 -- Other routes and the API stay protected

- GIVEN a browser with no console session
- WHEN it requests `/gateways`
- THEN the BFF SHALL redirect it to sign in, as before
- AND a request to `/api/hypershell/v1/gateways` without a session SHALL be refused, as before

#### Scenario: WEB-UDOC-02.03 -- Look-alike paths are not public

- GIVEN a browser with no console session
- WHEN it requests `/docsx`, `/docs/../gateways`, or `/docs/%2e%2e/gateways`
- THEN none of these requests SHALL receive the public docs exception

### Requirement: WEB-UDOC-03 -- Session-Aware Docs Rendering

Docs pages SHALL find the session state from the browser session resource
(WEB-AUTH-03). A signed-out docs page SHALL send no `/api/*` request, so the
console's re-authentication redirect never starts on page load.

For a signed-out reader, every docs page SHALL render its full prose, diagrams,
and copyable commands. Each executable cell SHALL show a link labeled "Log in to
run this step here" in place of its Run action. The link SHALL go to
`/auth/login?return_to=<path and query of the current docs page>`, so the reader
returns to the same page after sign-in. The application masthead on a docs page
SHALL show a login action in place of the user identity. When the session
resource cannot be read, the page SHALL render as signed out. This includes a
session store that is unavailable (SEC-OIDC-16): on docs routes the console SHALL
render the docs page as signed out in place of the retryable unavailable state
that other routes show. The docs page, including its masthead login action and
the cell login links, SHALL then follow the signed-out rules above, because the
reader chooses to follow them and nothing navigates by itself. On other routes,
the masthead SHALL NOT show the login action during the outage (SEC-OIDC-16.02).
The `hsctl` terminal SHALL follow WEB-TERM-01 during the outage on every route.

For a signed-in reader, executable cells (WEB-UDOC-05) and the `hsctl` terminal
(WEB-TERM) SHALL run against the HyperShell API through the existing session
cookie. When a cell request needs re-authentication, the cell SHALL show the same
login link with the current docs path as `return_to`.

No request on a docs page, including the application shell's own requests such
as the platform policy access check (WEB-PADM-01), SHALL navigate to sign-in when
it needs re-authentication. A shell request that is refused this way SHALL hide
what it controls, and the console SHALL read the session resource again, so the
masthead and the cells show the reader as signed out.

#### Scenario: WEB-UDOC-03.01 -- Signed-out runbook renders without API traffic

- GIVEN a signed-out reader
- WHEN the reader opens `/docs/runbooks/github-jira`
- THEN all steps, prose, and copyable commands SHALL render
- AND each executable cell SHALL show "Log in to run this step here" linked to `/auth/login?return_to=%2Fdocs%2Frunbooks%2Fgithub-jira`
- AND the page SHALL send no `/api/*` request

#### Scenario: WEB-UDOC-03.02 -- Sign-in returns the reader to the page

- GIVEN a signed-out reader on `/docs/refusals/resource-limits?policy=sandbox-cpu-limit`
- WHEN the reader signs in through the cell link
- THEN the console SHALL return the reader to `/docs/refusals/resource-limits?policy=sandbox-cpu-limit`

#### Scenario: WEB-UDOC-03.03 -- Expired session on page load offers sign-in

- GIVEN the session resource reports a signed-in reader whose session can no longer be refreshed
- WHEN the reader opens `/docs/runbooks/github-jira` and any Step 1 read on page load (the gateway list, cluster placements, or placement availability) needs re-authentication
- THEN the console SHALL read the session resource again
- AND when it reports the reader signed out, Step 1 SHALL show "Log in to run this step here" linked to `/auth/login?return_to=%2Fdocs%2Frunbooks%2Fgithub-jira`

#### Scenario: WEB-UDOC-03.04 -- Expired session on a refusal link stays on the page

- GIVEN the session resource reports a signed-in reader whose session can no longer be refreshed
- WHEN the reader opens `/docs/refusals/resource-limits?policy=sandbox-cpu-limit` and the application shell's platform policy access check needs re-authentication
- THEN the page SHALL NOT navigate to sign-in
- AND the platform policy navigation item SHALL stay hidden
- AND the console SHALL read the session resource again, and the masthead SHALL show the login action linked to `/auth/login?return_to=%2Fdocs%2Frefusals%2Fresource-limits%3Fpolicy%3Dsandbox-cpu-limit`

### Requirement: WEB-UDOC-04 -- Calm Layout and Docs Home

Docs pages SHALL use a single readable column no wider than 760 CSS pixels, with
generous spacing and PatternFly 6 components and tokens (UIS-PFLY-01). Docs pages
SHALL NOT show status labels or badges as decoration, gateway status summaries,
or a search control. Each runbook step SHALL show at most one primary button.

The docs home SHALL contain, in order:

1. A title and a one-line subtitle.
2. Two clickable cards, each with a title, a one-sentence description, and a
   trailing arrow:
   - **GitHub and Jira sandbox**: "Set up a sandbox that can reach GitHub and Jira
     Cloud." It links to `/docs/runbooks/github-jira`.
   - **GitLab and Jira sandbox**: "Set up a sandbox that can reach internal Red Hat
     GitLab and Jira. Requires Red Hat VPN." It links to
     `/docs/runbooks/gitlab-jira`.
3. One muted line of text with links to **Install hsctl**
   (`/docs/cli/install-hsctl`), **View resource limit help**
   (`/docs/refusals/resource-limits`) and the sandbox service authentication
   article (`/docs/services/authentication`).

The docs home SHALL send no HyperShell API request.

Every docs article page (the two runbooks, Install hsctl, the resource limit
help page, and the sandbox service authentication article) SHALL show a PatternFly `Breadcrumb` above its title as its way back
to the docs home (`patterns/foundations/page-layout.md`). The breadcrumb SHALL
have two items: the docs home, which links to `/docs`, and the current article,
which is not a link and is marked as the current page. The breadcrumb SHALL use
the shared localized breadcrumb navigation name. Article pages SHALL NOT also
show a separate back link to the docs home. The docs home itself shows no
breadcrumb.

#### Scenario: WEB-UDOC-04.01 -- Docs home shows two task cards

- GIVEN any reader
- WHEN the reader opens `/docs`
- THEN the page SHALL show the title, the subtitle, the two runbook cards, and the muted help line
- AND each card SHALL be one link target with the described title and description
- AND the page SHALL send no `/api/hypershell/*` request

#### Scenario: WEB-UDOC-04.02 -- Article pages show a breadcrumb to the docs home

- GIVEN any reader
- WHEN the reader opens `/docs/cli/install-hsctl`
- THEN a breadcrumb SHALL appear above the page title
- AND its first item SHALL link to `/docs`
- AND its last item SHALL name the Install hsctl article, SHALL NOT be a link, and SHALL be marked as the current page
- AND the page SHALL show no separate back link to the docs home

### Requirement: WEB-UDOC-05 -- Notebook-Style Executable Cells

Each runbook step SHALL be a cell that contains a step number, a short title,
short prose, a statement of where the step runs ("Runs here in your browser" or
"Run in your local terminal"), and a command block with a Copy action. A cell
that runs in the browser SHALL show the equivalent `hsctl` command in its command
block, built with the CLI placement flags (CLI-PLC), and SHALL have one Run
action.

Run SHALL perform the step through the gateway management UI package application
ports (WEB-PKG-04, UIS-HEX). It SHALL NOT call the generated SDK directly and
SHALL NOT need the browser `hsctl` runtime. While the step runs, the cell SHALL
show a dark, read-only output pane directly below the command, and Run SHALL be
disabled to prevent a duplicate submission. The output pane SHALL render text
only.

When a browser cell produces a gateway, every later cell SHALL update its
commands with that gateway's authorized values. Until those values exist, a later
cell SHALL show clearly marked placeholders and SHALL name the step that supplies
them. After Step 1 reaches `Running`, its Run action SHALL become a secondary
**Re-check** action, so the primary focus moves to Step 2.

Every cell run SHALL append its command and output to the shared terminal history
tagged `[runbook]` (WEB-TERM-07), and the cell SHALL offer an **Open in terminal**
link that opens the terminal at that entry.

URL query parameters and runbook defaults MAY prefill cell inputs. A cell SHALL
send a state-changing request only after the reader activates Run, never on page
load, on navigation, or when a prefilled value changes.

#### Scenario: WEB-UDOC-05.01 -- Prefill never submits

- GIVEN a signed-in reader opens a runbook URL whose query prefills a gateway name
- WHEN the page loads
- THEN the name field SHALL show the prefilled value
- AND no gateway create request SHALL be sent until the reader activates Run

#### Scenario: WEB-UDOC-05.02 -- Running Step 1 updates later steps and demotes Run

- GIVEN a signed-in reader runs Step 1
- WHEN the created gateway reaches `Running` with its connection values
- THEN Step 2 SHALL show commands that contain that gateway's authorized values
- AND the Step 1 primary Run action SHALL be replaced by a secondary Re-check action
- AND the run SHALL appear in the terminal history tagged `[runbook]`

### Requirement: WEB-UDOC-06 -- GitHub and Jira Sandbox Runbook

`/docs/runbooks/github-jira` SHALL contain three steps.

1. **Choose or create a gateway (runs in the browser).** The reader SHALL be
   able to select an existing gateway they can access, or create one. The new
   gateway name SHALL be prefilled with a name from the Quick create name generator (WEB-HOME-13), and the reader MAY edit it. The
   placement intent SHALL be the first available of: `selector: ["provider/kind"]`
   (local development, as in Quick create, WEB-HOME-12);
   `selector: ["network/public", "provider/ibm"]` with
   `excludedSelector: ["runtime/kata"]`; and
   `selector: ["network/public", "provider/aws"]` (WEB-PLC-01). Availability
   SHALL come from one batch availability request (WEB-PLC-04). When no public
   placement is available, Run SHALL be disabled and the cell SHALL state why.
   After create, the cell SHALL show the lifecycle as it moves through `Pending`,
   `Provisioning`, and `Running`, using the bounded polling rules of
   WEB-UIEX-03. A gateway that is waiting for a matching cluster (WEB-PLC-07)
   SHALL be shown as waiting for placement. Because the API server places a
   gateway when it creates it (PLAT-DATA-02), a created gateway that is waiting
   for placement SHALL end the run as failed and say that no cluster can host
   it yet. The cell SHALL keep following the gateway and SHALL enable its
   controls again, so the reader can choose another gateway. A run SHALL also
   end when a background status request fails; polling SHALL stop until the
   reader runs the step again, and a request that needs re-authentication SHALL
   show the login link of WEB-UDOC-03.
2. **Connect the OpenShell CLI (run in your local terminal).** The cell SHALL show
   the OpenShell CLI installation command and the `openshell gateway add` command,
   built with the same builders, shell-argument encoding, readiness rule, and
   missing-value handling as the gateway Connection tab (WEB-UIEX-03,
   WEB-UIEX-05).
3. **Create the sandbox (run in your local terminal).** The cell SHALL show
   OpenShell provider commands for GitHub and Jira that read their credentials
   from the reader's own environment, then an `openshell sandbox create` command
   that attaches those providers (without `--driver-config-json`, so the gateway
   applies the platform default resources), and connects to the sandbox only
   when the create succeeds (the connect command is chained to it with `&&`).
   The page SHALL NOT ask for, display, or store a GitHub or Jira credential.

#### Scenario: WEB-UDOC-06.01 -- Public placement unavailable

- GIVEN the availability response reports no eligible Kind, IBM Cloud public, or AWS public cluster
- WHEN a signed-in reader views Step 1
- THEN the create Run action SHALL be disabled
- AND the cell SHALL state that no public placement is currently available

#### Scenario: WEB-UDOC-06.02 -- Step 2 uses the Connection tab command

- GIVEN Step 1 produced a `Running` gateway with endpoint and OIDC values
- WHEN Step 2 renders
- THEN its `openshell gateway add` command SHALL equal the command the gateway Connection tab builds for the same gateway

#### Scenario: WEB-UDOC-06.03 -- New gateway waits for placement

- GIVEN a signed-in reader runs Step 1 to create a gateway
- AND the created gateway stays `Pending` with no cluster
- WHEN the create response arrives
- THEN the cell SHALL show the gateway as waiting for placement and SHALL say that no cluster can host it yet
- AND the run SHALL end, and the gateway choice and name controls SHALL be enabled
- AND the cell SHALL keep following the gateway until it runs or the reader chooses another

#### Scenario: WEB-UDOC-06.04 -- Session expires while the cell follows a gateway

- GIVEN Step 1 follows a gateway that is `Provisioning`
- WHEN a background status request needs re-authentication
- THEN the run SHALL end as failed and polling SHALL stop
- AND the cell SHALL show "Log in to run this step here" with the current docs path as `return_to`

### Requirement: WEB-UDOC-07 -- GitLab and Jira Sandbox Runbook

`/docs/runbooks/gitlab-jira` SHALL state "Requires Red Hat VPN" in plain text in
its subtitle and SHALL contain three steps.

1. **Choose or create a Red Hat VPN gateway (runs in the browser).** The step
   SHALL behave as WEB-UDOC-06 Step 1, except that an existing gateway is
   eligible only when the managed cluster it is placed on has the `network/vpn`
   capability (the gateway API does not return the placement intent, so a
   gateway that is still waiting for placement is not eligible), and a new gateway uses
   `selector: ["network/vpn", "provider/aws"]` (WEB-PLC-01). When the availability
   response reports no eligible VPN cluster, Run SHALL be disabled and the cell
   SHALL show the unavailability reason (WEB-PLC-04). The step SHALL read the
   capabilities of the placed clusters with a deduplicated batch lookup of
   ManagedCluster records by id (UIS-PERF-02 rule 3). Each batch SHALL carry at
   most 25 cluster ids, with `size` set to the constant 25, so every request URL
   stays shorter than 2 KiB; larger input SHALL be split into consecutive batches.
   For a gateway page of at most 100 gateways, the lookup SHALL send at most 4
   requests. The gateway response does not embed cluster capabilities, because a
   gateway reader may not hold ManagedCluster read authority.
2. **Check the VPN and connect the OpenShell CLI (run in your local terminal).**
   The cell SHALL first show a `curl` command that requests the internal Red Hat
   GitLab URL from the shared external-link registry and explain that HTTP `200`
   or `302` means the reader is on the Red Hat VPN, and that any other result
   means the reader must connect to the VPN first. The cell SHALL then show the
   gateway connection commands of WEB-UDOC-06 Step 2.
3. **Create the sandbox (run in your local terminal).** The step SHALL behave as
   WEB-UDOC-06 Step 3, with GitLab in place of GitHub.

#### Scenario: WEB-UDOC-07.01 -- VPN placement unavailable

- GIVEN the availability response reports no eligible cluster for `["network/vpn", "provider/aws"]`
- WHEN a signed-in reader views Step 1
- THEN the create Run action SHALL be disabled
- AND the cell SHALL show why VPN placement is unavailable

#### Scenario: WEB-UDOC-07.02 -- Cluster capability lookup is batched

- GIVEN the placement lookup receives 101 distinct cluster ids, some of them repeated
- WHEN the lookup runs
- THEN it SHALL send 5 ManagedCluster list requests, each with at most 25 ids and `size=25`
- AND every request URL SHALL be shorter than 2 KiB, and no id SHALL be requested twice

### Requirement: WEB-UDOC-08 -- Install hsctl Page

`/docs/cli/install-hsctl` SHALL present macOS and Linux tabs. The selected tab
SHALL use the validated `os` search parameter with the values `macos` and
`linux` (WEB-DATA-02). When the parameter is absent or invalid, the page SHALL
select the tab for the operating system it detects from the browser
(`navigator.userAgentData.platform`, then `navigator.platform`, then
`navigator.userAgent`). When detection finds neither macOS nor Linux, the page
SHALL select Linux. A manual tab selection SHALL override detection. A note SHALL
name `hsctl-windows-amd64.exe` for Windows readers.

Each tab SHALL show one copyable command block that:

1. finds the CPU architecture on the reader's machine with `uname -m` and maps it
   to `amd64` or `arm64`, and stops with a clear message for any other value;
2. downloads the matching release asset (`hsctl-darwin-arm64`,
   `hsctl-darwin-amd64`, `hsctl-linux-amd64`, or `hsctl-linux-arm64`, CLI-REL-01)
   and `SHA256SUMS` from the same release (CLI-REL-03);
3. verifies the asset against `SHA256SUMS` and stops when verification fails;
4. makes the file executable, installs it as `hsctl` in `~/.local/bin`, and adds
   that directory to `PATH` for the current shell; and
5. runs `hsctl version` to confirm the installation.

The release location SHALL come from the optional BFF setting
`HSCTL_DOWNLOAD_BASE_URL`: the absolute `https` URL of one release's download
directory (for example
`https://github.com/openshift-online/hypershell/releases/download/<release-bundle-tag>`),
written literally as `https://` followed by the host (forms that a URL parser
repairs, such as `https:host/...`, `https:/host/...`, or backslash separators,
are invalid), with no credentials or userinfo (not even an empty `@`),
backslashes, whitespace, control or format characters, query, or fragment. The BFF SHALL fail startup when the value is set and
invalid, and SHALL expose a valid value to the browser through the runtime
configuration allowlist as `hsctl_download_base_url` (WEB-DPLY-02). When the
setting is omitted, the commands SHALL read the release tag from an `HSCTL_RELEASE`
shell variable, and the page SHALL link to the HyperShell repository releases page
from the shared external-link registry and tell the reader to choose the release
that matches their HyperShell deployment. The page SHALL NOT link to a release
through GitHub's `latest` designation, because publication does not move it
(CLI-REL-03).

The page SHALL include an **Open hsctl terminal** button that opens the site-wide
terminal (WEB-TERM-01).

#### Scenario: WEB-UDOC-08.01 -- Detected macOS selects the macOS tab

- GIVEN a browser that reports a macOS platform and a URL without `os`
- WHEN the reader opens `/docs/cli/install-hsctl`
- THEN the macOS tab SHALL be selected
- AND selecting the Linux tab SHALL set `os=linux` and show the Linux command

#### Scenario: WEB-UDOC-08.02 -- Configured release location

- GIVEN `HSCTL_DOWNLOAD_BASE_URL` is a valid release download URL
- WHEN the Linux command renders
- THEN it SHALL download the asset and `SHA256SUMS` from that URL
- AND it SHALL verify the checksum before it makes the file executable

#### Scenario: WEB-UDOC-08.03 -- No configured release location

- GIVEN `HSCTL_DOWNLOAD_BASE_URL` is not set
- WHEN the page renders
- THEN the commands SHALL use the `HSCTL_RELEASE` shell variable for the release tag
- AND the page SHALL link to the repository releases page and explain how to choose the release

### Requirement: WEB-UDOC-09 -- Resource Limit Refusal Page

`/docs/refusals/resource-limits` is the direct-link help page for a sandbox
request that a platform gateway policy refused because of its CPU or memory
values (PLAT-PGP-14). Its copy SHALL use plain user language and SHALL NOT
contain the terms `interceptor`, `Cedar`, `ConfigMap`, `gRPC`, or `sidecar`.

The page SHALL read the optional query parameters `policy` and `gateway`. A value
SHALL be shown only when it is 1 to 128 characters of ASCII letters, digits,
`.`, `_`, or `-`; the page SHALL ignore any other value. Shown values SHALL appear
as text in a quiet metadata line near the title.

In order, the page SHALL show:

1. A short statement that a platform rule refused the sandbox because of its CPU
   or memory values, and that the refusal message names each value and its limit.
2. Above the fold, a copyable `openshell sandbox create` command with no resource
   settings (and no `--driver-config-json`), with the explanation that the
   gateway then applies the platform default resources, which every policy allows
   (PLAT-PGP-04, PLAT-PGP-08). It SHALL also show a second command using the
   `--cpu` and `--memory` flags (for example `--cpu 500m --memory 512Mi`) for
   readers who need explicit limits within the policy bound.
3. A Blocked and Allowed comparison of one refused and one allowed request. The
   Blocked title SHALL start with the shared danger status icon and the Allowed
   title with the shared success status icon, in their status colors
   (`patterns/foundations/icon-status-tokens.md`). The icons SHALL be hidden from
   assistive technology, because the visible title names the outcome.
4. A copyable exception request message for the platform team, prefilled with the
   shown `policy` and `gateway` values or clearly marked placeholders, and a link
   to the HyperShell support channel from the shared external-link registry
   (WEB-HOME-09).
5. A three-node diagram (your request, the platform rule check, and sandbox
   created or refused) rendered as SVG with `role="img"`, a `<title>`, a `<desc>`,
   and text or shape cues in addition to color.

#### Scenario: WEB-UDOC-09.01 -- Valid query context is shown as text

- GIVEN a reader opens `/docs/refusals/resource-limits?policy=sandbox-cpu-limit&gateway=team-a`
- WHEN the page renders
- THEN the metadata line SHALL show `sandbox-cpu-limit` and `team-a` as text
- AND the exception request message SHALL contain both values

#### Scenario: WEB-UDOC-09.02 -- Invalid query value is ignored

- GIVEN a reader opens the page with `policy=<script>x</script>`
- WHEN the page renders
- THEN the page SHALL NOT show the value anywhere
- AND the exception request message SHALL show the policy placeholder

#### Scenario: WEB-UDOC-09.03 -- Copy contains no internal terms

- GIVEN the localized message catalog for the refusal page
- WHEN it is checked for `interceptor`, `Cedar`, `ConfigMap`, `gRPC`, and `sidecar`
- THEN no message SHALL contain any of them

### Requirement: WEB-UDOC-10 -- Command Blocks and Content Safety

Every command block on a docs page SHALL use the shared command block component
and shell syntax highlighting of the gateway Connection tab (WEB-UIEX-03), which
renders React elements. Docs pages SHALL NOT add a second highlighter or
tokenizer. Docs pages SHALL NOT use React's raw-HTML prop, DOM HTML properties or
methods, or any other HTML-injection path, and SHALL pass
`make check-forbidden-dom-injection`. Every value from an API response, the URL,
or reader input SHALL be encoded as a safe shell argument before it enters a
command. Each Copy action SHALL have a localized accessible name and visible
success or failure feedback.

#### Scenario: WEB-UDOC-10.01 -- Shell metacharacters stay inert

- GIVEN a gateway name or query value that contains `$(`, a backtick, `;`, or a quote
- WHEN a command that uses the value renders and is copied
- THEN the value SHALL appear in the command as one safely quoted shell argument

### Requirement: WEB-UDOC-11 -- Accessibility and Motion

Docs pages SHALL meet UIS-A11Y. Runbook steps SHALL use an ordered list structure
with a visible label for each step. Tabs, cards, cells, and Copy actions SHALL be
fully operable by keyboard with a visible focus indicator that has at least 3:1
contrast. Lifecycle changes in a cell SHALL be announced through a polite live
region and SHALL NOT move focus. Status SHALL be conveyed by text as well as
color. Animation and smooth scrolling SHALL run only under
`prefers-reduced-motion: no-preference` (UIS-A11Y-08).

#### Scenario: WEB-UDOC-11.01 -- Status changes are announced without moving focus

- GIVEN keyboard focus is on the Step 1 Run action
- WHEN the created gateway moves from `Provisioning` to `Running`
- THEN a screen reader SHALL hear the new status
- AND keyboard focus SHALL stay where it was

### Requirement: WEB-UDOC-12 -- Boundary, Probes, and Localization

Docs workflows SHALL keep external effects behind application-owned ports and
SHALL keep React, TanStack Query, the BFF, and the generated SDK outside the
boundary (UIS-HEX). Gateway data in runbook cells SHALL use TanStack Query with
explicit freshness and SHALL be invalidated after a successful create
(WEB-DATA-01, WEB-DATA-03). Docs pages SHALL publish typed domain facts through
the fan-out probe port (UIS-OBS) for docs page viewed, sign-in prompt shown, and
runbook step run started, succeeded, and failed. Each started run SHALL publish
one final fact; a run that the reader leaves before it ends SHALL publish its
failed fact with failure kind `cancelled`. Probe payloads SHALL use route
templates and SHALL NOT contain query values, gateway or policy names, commands,
or command output. All user-facing copy SHALL be FormatJS messages in
`components/web-console/locales/en.json` (WEB-I18N-01, UIS-I18N).

#### Scenario: WEB-UDOC-12.01 -- Probe payload excludes reader context

- GIVEN a reader opens `/docs/refusals/resource-limits?policy=sandbox-cpu-limit&gateway=team-a`
- WHEN the docs page viewed fact is published
- THEN its payload SHALL contain the route template `/docs/refusals/resource-limits`
- AND it SHALL NOT contain `sandbox-cpu-limit` or `team-a`

#### Scenario: WEB-UDOC-12.02 -- Leaving mid-run ends the run's facts

- GIVEN a signed-in reader activated Run in Step 1 and the run has not ended
- WHEN the reader leaves the page
- THEN the console SHALL publish the runbook step run failed fact with failure kind `cancelled`
- AND it SHALL publish no further fact for that run

### Requirement: WEB-UDOC-13 -- Verification

Each docs page SHALL have Storybook stories for its signed-out, signed-in, and
error states, and runbook cells SHALL have stories for idle, running, `Running`,
placement unavailable, and failed states. The Install `hsctl` page SHALL have
stories with and without `HSCTL_DOWNLOAD_BASE_URL`. The sandbox service
authentication article sends no API request, so it SHALL have signed-out and
signed-in stories and no error story. The production BFF smoke test
(WEB-QUAL-03) SHALL request every docs route directly without a session and
SHALL confirm the SPA document, and SHALL confirm that `/gateways` and `/api/*`
still require a session. Playwright journeys SHALL cover a signed-out refusal
link, sign-in return, and a signed-in Step 1 run. When approved mockups are added
under `specs/web-console/mockups/docs/`, these pages SHALL pass the web-console
completion gate, including the parity checks of UIS-VER-10.

#### Scenario: WEB-UDOC-13.01 -- Smoke test covers public docs and protected routes

- GIVEN the built production BFF with OIDC configured
- WHEN the smoke test runs without a session
- THEN each docs route SHALL return the SPA document
- AND `/gateways` SHALL redirect to sign in and `/api/hypershell/v1/gateways` SHALL be refused

### Requirement: WEB-UDOC-14 -- Sandbox Service Authentication Article

`/docs/services/authentication` explains the two authentication modes of a
managed sandbox service (`../platform/sandbox-service-exposure.spec.md`,
OSG-SVCX-13 and OSG-SVCX-14). Owners use it to choose a mode, and application
developers and client authors use it to build against a mode. It SHALL name the
modes **HyperShell SSO** and **Application-managed authentication**, the same
names as the Services tab (WEB-GLIS-33). The Services tab heading and the
confirmation for application-managed authentication link to it (WEB-GLIS-33.01,
WEB-GLIS-33.11). It is a static article: it SHALL send no HyperShell API
request, and it SHALL render the same content for signed-out and signed-in
readers.

The article SHALL state the behavior of OSG-SVCX-13 and OSG-SVCX-14, and SHALL
use the exact header names, cookie prefixes, path prefix and status codes of
those requirements. When those requirements change, the article SHALL change
with them. Its copy SHALL use plain user language. In order, it SHALL contain:

1. **Overview.** One short paragraph for each mode, with when to choose it.
   HyperShell SSO is the default. Switching to application-managed
   authentication needs a gateway owner or administrator and an explicit
   confirmation for each service.
2. **Comparison table.** The complete table of OSG-SVCX-13: who admits requests,
   the caller's `Authorization`, `X-HyperShell-*`, proxy credentials and
   forwarded identity headers, platform cookies and proxy-generated
   credentials, and application cookies and `Set-Cookie`, for both modes. It
   SHALL say that the table also applies to the opening HTTP request of a
   WebSocket connection.
3. **Headers and cookies in detail.** The removed request headers; the identity
   headers that HyperShell SSO adds, with the values they carry; the
   `Authorization` syntax rule and the `400` response for a duplicate,
   malformed or, in application-managed authentication, non-`Bearer` header; the reserved cookie prefixes and what they cover; the
   request and response cookie rules; the cookies that cannot pass (reserved
   names, cookies with a `Domain` attribute and fields that cannot be parsed);
   the reserved `/oauth2` path and `/oauth2/` path prefix; and the `403` response to a foreign
   `Origin`.
4. **HyperShell SSO: what it does and does not do.** Browser users must sign in
   with Red Hat SSO. A signed-in user may have no gateway or workspace
   membership, and sign-in alone grants no permission in the application, so
   the application must authorize each user. Every application on a service
   with HyperShell SSO receives the profile data of each signed-in caller: the
   user ID always, the name when the identity provider supplies it, and the
   email only when it is verified. An application can trust the identity
   headers only for requests that arrive through HyperShell ingress. The
   article SHALL warn that other paths to the workload bypass ingress, for
   example processes in the same sandbox, port forwarding with the OpenShell
   CLI, and gateway-mediated addresses that a gateway with legacy routing still
   serves, and that these paths can carry forged identity headers.
5. **Application-managed authentication: two opt-ins.** A caller `Bearer`
   credential reaches the application only when both hold: the service owner
   declared the service in OpenShell with bearer passthrough
   (`openshell service expose <sandbox> <port> <service> --authorization-mode bearer-passthrough`;
   the OpenShell default is `strip`), and a gateway owner or administrator
   switched the service to application-managed authentication in HyperShell.
   The article SHALL show how to check the OpenShell setting
   (`openshell service list <sandbox>`, `AUTHORIZATION` column), SHALL say
   that HyperShell cannot verify it, that only the `Bearer` scheme is
   supported, and that exposing the service again creates a new declaration
   revision, which ends the earlier grant and needs a new confirmation. It
   SHALL say that HyperShell SSO removes `Authorization` even when bearer
   passthrough is enabled, and that switching modes changes only HyperShell
   policy and restarts nothing.
6. **Application-managed authentication: risks.** The service is reachable from
   the internet, including by anonymous callers, and HyperShell checks no
   credential. The article SHALL explain token theft and replay; that code
   running in the sandbox, including untrusted code, can read every forwarded
   credential; and that an endpoint without its own authentication is open to
   anyone. The application SHALL be told to protect every route and every
   WebSocket handshake. Clients SHALL be told to use credentials scoped to the
   target service, to restrict their lifetime and audience where the issuer
   supports it, to verify the destination address before they send a
   credential, and to never forward credentials across redirects. The article
   SHALL tell readers never to reuse Red Hat SSO, HyperShell or gateway tokens
   as application credentials, and SHALL explain that HyperShell cannot tell
   such a token apart from an application token. It SHALL explain that TLS
   protects the credential in transit and that the destination application can
   read it.
7. **Sessions, CSRF and origin.** Session cookies of the platform and of the
   application stay separate. Each service host keeps its own host-only
   cookies. The application still needs CSRF protection for state changes that
   rely on cookies. HyperShell rejects a request whose `Origin` is not the
   service origin.
8. **Changing or revoking access.** A mode change applies to new requests once
   the gateway applies it, and established streams opened under the earlier
   mode end. A replaced service starts with HyperShell SSO. The article SHALL
   explain how to restore HyperShell SSO from the Services tab or with `hsctl`,
   how to remove exposure (turning service exposure off for the gateway, or
   deleting the service with the OpenShell CLI), and when to rotate a
   credential: after it was sent to the wrong application, after it was sent to
   any service with application-managed authentication that is not its
   audience, and when a platform credential was sent to such a service.
9. **Examples.** An HTTP request and a WebSocket opening request that send an
   application `Authorization: Bearer` header to a service with
   application-managed authentication, and an OCE client that connects to a
   Codex app-server in a sandbox, including the OpenShell command that
   declares the service with bearer passthrough. The examples SHALL use placeholders such as `<service-host>` and
   `<application-token>` and never a real host or credential. The article SHALL
   explain that browser WebSocket APIs cannot set an arbitrary `Authorization`
   header, so a browser client needs a non-browser component or another
   mechanism that the application supports.
10. **Troubleshooting.** For each symptom, the cause and the fix:
   - a redirect to `/oauth2/start`: the service uses HyperShell SSO, or the
     switch is still being applied;
   - `401` from HyperShell: HyperShell SSO did not find a valid platform
     credential;
   - `401` or `403` from the application: the application rejected the
     credential;
   - `400`: a duplicate or malformed `Authorization` header, or a scheme other
     than `Bearer` in application-managed authentication;
   - `403` from HyperShell: a foreign `Origin`;
   - `421`: the TLS server name and the host differ;
   - `404`: the service host is unknown, withdrawn or not yet served;
   - a credential or cookie that does not reach the application: the service
     uses HyperShell SSO, the change is not yet applied, the OpenShell
     authorization mode is `strip`, the service was exposed again and needs a
     new confirmation, the client is a browser WebSocket, or the cookie has a
     reserved name or a `Domain` attribute.

The article SHALL follow WEB-UDOC-04 (layout and breadcrumb), WEB-UDOC-10
(command blocks and content safety), WEB-UDOC-11 (accessibility) and WEB-UDOC-12
(probes and localization). The comparison table SHALL be a semantic table with
column and row headers, readable at narrow widths.

#### Scenario: WEB-UDOC-14.01 -- Signed-out reader opens the article from a link

- GIVEN a browser with no console session
- WHEN it opens `/docs/services/authentication`
- THEN the BFF SHALL return the SPA document without a redirect to sign in (WEB-UDOC-02)
- AND the article SHALL render all sections, the comparison table and every example
- AND the page SHALL send no `/api/*` request

#### Scenario: WEB-UDOC-14.02 -- The article matches the ingress contract

- GIVEN the localized messages of the article
- WHEN they are compared with OSG-SVCX-13
- THEN every removed header, identity header, reserved cookie prefix, `Set-Cookie` rule, reserved path and status code of OSG-SVCX-13 SHALL appear in the article with the same name or value
- AND the article SHALL use the names HyperShell SSO and Application-managed authentication, and SHALL NOT call application-managed authentication "public"

#### Scenario: WEB-UDOC-14.03 -- Examples contain no real credential

- GIVEN the HTTP, WebSocket and OCE to Codex examples
- WHEN they render and are copied
- THEN each SHALL use the `<service-host>` and `<application-token>` placeholders
- AND none SHALL contain a real host, token or cookie value
