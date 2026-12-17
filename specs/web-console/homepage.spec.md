# Homepage

> **Dashboard-operator access (WEB-OPS-04, SEC-RBAC-37):** wherever this document uses `platform:admin` as the gate for a dashboard page, metric route, fleet-wide aggregate, navigation item, or badge, the gate SHALL admit a dashboard operator: a user with `dashboard:viewer` or `platform:admin` (`platform:admin` implies `dashboard:viewer`). Gateway-administration capabilities outside the dashboard keep requiring `platform:admin`.

**Status:** Active
**Version:** 1.3.0
**Applies to:** `components/web-console` SPA and BFF, `packages/gateway-management-ui`, `packages/operational-dashboard-ui`, `components/api-server` placement contract
**Tracks:** [GitHub issue 662](https://github.com/openshift-online/hypershell/issues/662), [HYPERSHELL-358](https://redhat.atlassian.net/browse/HYPERSHELL-358)

## Purpose

Define the authenticated HyperShell homepage, its route relationship to the gateway list, the authorized data sources for every dynamic value, optional user-facing announcements, and the route and external-link registries used by the page. The homepage is the normal entry point for the web console. It gives users a concise gateway-health view, entry to gateway creation and dashboards, configured support contact, and curated external learning links. A design reference mockup is at `specs/web-console/mockups/homepage/homepage.tsx` (`Mockups/Homepage` stories; design intent, not a contract).

## Requirements

### Requirement: WEB-HOME-01 -- Routes

The web console SHALL render `HomepagePage` at `/`. The gateway-list experience, with its filtering, sorting, pagination, query-string state, deleted-gateway and renamed-gateway handling, and authorization behavior, SHALL live at `/gateways`. The `/gateways/new`, `/gateways/:gatewayId`, `/dashboard`, dashboard subroutes, `/metrics`, and `/login` routes SHALL remain available.

The dashboard-dedicated hostname exception SHALL remain: when the browser hostname selects the dashboard host, `/` SHALL render the existing operational dashboard instead of the homepage.

The BFF SHALL serve the SPA shell for direct navigation and refresh to `/`, `/gateways`, and every route declared in the browser route contract.

#### Scenario: WEB-HOME-01.01 -- Root renders the homepage

- GIVEN an authenticated user navigates to `/`
- WHEN the SPA renders
- THEN the homepage SHALL be visible
- AND the gateway list SHALL NOT be rendered at `/`

#### Scenario: WEB-HOME-01.02 -- Gateway list remains available

- GIVEN an authenticated user navigates directly to `/gateways?search=team&page=2`
- WHEN the SPA renders
- THEN the gateway list SHALL restore the query-string state
- AND filtering, sorting, pagination, and authorization SHALL apply

#### Scenario: WEB-HOME-01.03 -- Dashboard host keeps its root behavior

- GIVEN a dashboard administrator opens `/` on the dashboard-dedicated hostname
- WHEN the SPA renders
- THEN the operational dashboard SHALL be rendered
- AND the homepage SHALL NOT be rendered

### Requirement: WEB-HOME-02 -- Internal Route Registry

The web console SHALL expose one internal route registry for the homepage, gateway list, gateway create, gateway detail, dashboard, dashboard subroutes, metrics, login, and other routes referenced by affected production components. React Router definitions, BFF SPA-route handling, and all component-level links and navigations SHALL use constants or helper functions from that registry. Gateway detail navigation SHALL use a helper such as `gatewayDetailPath(gatewayId)`.

Shared UI packages SHALL NOT import web-console route modules. The web-console composition root SHALL pass concrete route values through the existing shared navigation-provider contracts.

A static or unit check SHALL reject new hard-coded production path literals for the affected routes outside the registry and generated route contract.

#### Scenario: WEB-HOME-02.01 -- Links use route constants

- GIVEN the homepage, application shell, gateway list, gateway creation, gateway detail, and dashboard components are compiled
- WHEN the route-registry check runs
- THEN every affected internal link and navigation SHALL resolve to a registry constant or helper

#### Scenario: WEB-HOME-02.02 -- Shared packages remain route agnostic

- GIVEN `gateway-management-ui` and `operational-dashboard-ui` are compiled
- WHEN module boundaries are checked
- THEN neither package SHALL import a web-console route module
- AND both packages SHALL receive href values through their provider contracts

### Requirement: WEB-HOME-03 -- Homepage Layout

On extra-large viewports it SHALL use a two-column grid whose first column is twice as wide as the second. Column one SHALL contain the primary CTA card, Gateway health, and the configured support-channel card. Column two SHALL contain the role-dependent dashboard or platform-overview card and Learn and explore. Learn and explore SHALL list HyperShell repository, OpenShell docs, and OpenShell CLI links in one column.

The page-owned surface SHALL begin with a default PatternFly page-section header containing the visible `HyperShell homepage` title and its page description, followed by a filled secondary PatternFly body section that owns the homepage content and background (`patterns/foundations/page-layout.md`). The header title SHALL be the page's only `h1`; card titles SHALL be lower heading levels: each card title SHALL be an `h2`, and a heading inside a card, such as the Platform overview Gateways, Active sandboxes, and Cluster availability sections, SHALL be an `h3`, so the heading outline skips no level. The body section SHALL get its gray background from the PatternFly `secondary` variant alone and SHALL NOT repeat it with an inline style or custom CSS (RD-013).

When an announcement is configured, the homepage SHALL render an inline PatternFly info alert above the two-column grid. When no announcement is configured, the homepage SHALL render no alert.

The production page SHALL keep its established icon choices, descriptions, card hierarchy, spacing, responsive stacking, and PatternFly dark-mode chart text treatment. Changing them is a spec change.

The Gateway health card header icon is a status icon, not a product icon: it SHALL be the shared status icon of the card's summary tone (WEB-HOME-06, `patterns/status-summary.md`). The other card header icons keep their established product icons.

#### Scenario: WEB-HOME-03.01 -- Cards follow the defined hierarchy

- GIVEN the homepage renders with all data available
- WHEN the page is inspected
- THEN the CTA, Gateway health, support channel, role-dependent card, and Learn and explore cards SHALL appear in the order and proportions defined above

#### Scenario: WEB-HOME-03.02 -- Narrow viewports stack cards

- GIVEN the homepage renders at a narrow viewport
- WHEN the grid wraps
- THEN the cards SHALL stack without clipping controls or losing card boundaries

#### Scenario: WEB-HOME-03.03 -- Page header owns the only h1

- GIVEN an authenticated user opens `/`
- WHEN the homepage renders in the loaded, loading, or unavailable state
- THEN a default page-section header SHALL appear above the gray body section
- AND the header SHALL contain one visible `h1` with the homepage title and the page description
- AND no other element on the page SHALL be an `h1`
- AND each card title (Gateway health, Your dashboard or Platform overview, and Learn and explore) SHALL be an `h2`
- AND the body section SHALL have no inline background style

### Requirement: WEB-HOME-04 -- Role-Dependent Card

Users with the `platform:admin` role SHALL see Platform overview. Users without that role SHALL see Your dashboard. The card SHALL remain neutral while session loading is in progress so it does not flash the wrong role's card. The implementation SHALL reuse the existing session-role helper and role constant.

The platform-overview query SHALL be enabled only after the session is loaded and the user has `platform:admin`. It SHALL NOT be issued for a non-admin user.

#### Scenario: WEB-HOME-04.01 -- Administrator sees Platform overview

- GIVEN a loaded session with `platform:admin`
- WHEN the homepage renders
- THEN Platform overview SHALL be visible
- AND Your dashboard SHALL NOT be visible

#### Scenario: WEB-HOME-04.02 -- Non-admin sees Your dashboard

- GIVEN a loaded session without `platform:admin`
- WHEN the homepage renders
- THEN Your dashboard SHALL be visible
- AND Platform overview SHALL NOT be visible
- AND no platform-overview HTTP request SHALL be issued

#### Scenario: WEB-HOME-04.03 -- Session loading does not flash a role card

- GIVEN the session query is pending
- WHEN the homepage renders
- THEN the role-dependent card SHALL show a stable loading state
- AND neither role-specific card title SHALL be asserted as final content

### Requirement: WEB-HOME-05 -- Homepage Data Boundary

The browser SHALL obtain every dynamic homepage value from authorized same-origin BFF queries through application-owned adapters. Presentation components SHALL NOT call the SDK, browser `fetch`, Prometheus, or the API server directly. The browser SHALL NOT synthesize gateway totals, status counts, sandbox counts, cluster counts, cluster names, or attention lists from hard-coded production values.

The BFF SHALL expose:

- `GET /api/homepage/summary` for authenticated users, returning gateway health, attention entries, and Quick Create placement availability.
- `GET /api/homepage/platform-overview` only for users with `platform:admin`, returning gateway status counts, active-sandbox status counts, and cluster availability.

Both routes SHALL return aggregate JSON, preserve the signed-in user's authorized resource scope, and expose independent failure facts when a source fails. The platform-overview route SHALL reject a non-admin with HTTP `403`. The implementation MAY derive the aggregates from the existing gateway operations, operational-dashboard, metrics, or platform-inventory adapters when those adapters already provide the required facts.

Queries SHALL use TanStack Query keys that invalidate with the gateway and dashboard data they represent. The page SHALL keep retry and refetch behavior consistent with existing console queries.

#### Scenario: WEB-HOME-05.01 -- Values come from API responses

- GIVEN the homepage test harness supplies distinct gateway, sandbox, and cluster API responses
- WHEN the homepage renders
- THEN every visible dynamic value SHALL match the supplied response
- AND no mockup fixture value SHALL be used as a production fallback

#### Scenario: WEB-HOME-05.02 -- Non-admin cannot request platform overview

- GIVEN a loaded non-admin session
- WHEN the homepage mounts
- THEN the SPA SHALL NOT request `GET /api/homepage/platform-overview`
- AND a direct request to that route SHALL return HTTP `403`

### Requirement: WEB-HOME-06 -- Gateway Health

The Gateway health card SHALL show a status alert, a healthy-count progress bar, and the gateways that currently need attention. The BFF SHALL derive total, healthy, and attention counts and attention entries from authorized gateway data. Each attention entry SHALL identify the gateway, provide a localized reason and status, and link to that gateway's detail route.

Each attention entry SHALL show its status with the shared `GatewayStatus` component, passing the entry's status, the same way as the gateway list Status column (WEB-GLIS-03, `patterns/foundations/icon-status-tokens.md`). The shared status mapping SHALL choose the icon and color. An unrecognized status SHALL use the unknown appearance and SHALL NOT appear healthy. A warning or danger status SHALL show the shared localized **Attention required** label. The entry SHALL show the status once: it SHALL NOT render the raw status as a second text, and the status icon SHALL NOT carry a tooltip or `title` that repeats the status, so a screen reader announces it once. The homepage SHALL NOT keep its own status-to-icon mapping.

The card is a status summary (`patterns/status-summary.md`). It SHALL compute one summary tone from the summary response, using the shared status mapping for each attention entry's status (`patterns/foundations/icon-status-tokens.md`), with this precedence:

| Tone | When |
| --- | --- |
| Danger | At least one attention entry has a status with the danger appearance. |
| Warning | No attention entry has the danger appearance, and at least one has the warning appearance. |
| Good | There are no attention entries and `healthy` equals `total`. |
| Unknown | Every other case: attention entries exist but none has the danger or warning appearance (for example, only provisioning, pending, or unrecognized statuses), or there are no attention entries and `healthy` is less than `total`. |

An attention entry never makes the tone Good, because the gateway in it is not healthy. The homepage SHALL NOT keep its own status-to-tone mapping; it SHALL derive each entry's appearance from the shared mapping.

The tone SHALL drive every severity signal of the card:

- The card header icon SHALL be the shared status icon of the tone: danger, warning, success for Good, and the gray unknown icon for Unknown. While the summary is loading or unavailable, the header icon SHALL be the unknown icon. The icon sits next to the card title and the status message, so it SHALL be hidden from assistive technology.
- The status message SHALL be an inline alert. For Danger, Warning, and Good it SHALL use the danger, warning, and success alert variants. For Unknown it SHALL use the shared unknown appearance (the gray unknown icon) and SHALL NOT use a success, warning, or danger color.
- The healthy-count progress bar SHALL use the danger, warning, or success variant for those tones, and the default variant, with no status color, for Unknown.

The status message SHALL say:

- when attention entries exist, how many gateways need attention;
- when the tone is Good, that all gateways are healthy, with localized plurals: no gateways yet, one healthy gateway, or all healthy gateways;
- when there are no attention entries and `healthy` is less than `total`, how many of the gateways are healthy (for example, `3 of 5 gateways are healthy`), with localized plurals. It SHALL NOT say that the gateways are healthy.

The all-healthy message SHALL appear only when `healthy` equals `total`. When there are no attention entries, the card SHALL omit the attention list. When the summary source fails, only that card SHALL show a localized unavailable state with a Retry action (WEB-HOME-10).

#### Scenario: WEB-HOME-06.01 -- Attention entries are data driven

- GIVEN the summary response contains two gateways that need attention
- WHEN the homepage renders
- THEN both entries SHALL show the API-supplied names and reasons
- AND each entry SHALL navigate to the correct gateway detail route

#### Scenario: WEB-HOME-06.02 -- All gateways are healthy

- GIVEN the summary response contains five gateways, five healthy gateways, and no attention entries
- WHEN the homepage renders
- THEN the card SHALL report that all five gateways are healthy
- AND the status message, progress bar, and header icon SHALL use the success tone
- AND no attention entry SHALL be rendered

#### Scenario: WEB-HOME-06.04 -- Healthy-message plurals match the count

- GIVEN the summary response contains exactly one gateway and no attention entries
- WHEN the homepage renders
- THEN the card SHALL report that one gateway is healthy

- GIVEN the summary response contains no gateways
- WHEN the homepage renders
- THEN the card SHALL report that there are no gateways yet

#### Scenario: WEB-HOME-06.05 -- Attention entry status uses the shared status treatment

- GIVEN the summary response contains attention entries with the statuses `Degraded`, `Failed`, and `Initializing`
- WHEN the homepage renders
- THEN the `Degraded` entry SHALL show the warning icon with the localized **Attention required** label
- AND the `Failed` entry SHALL show the danger icon with the localized **Attention required** label
- AND the `Initializing` entry SHALL show the gray unknown icon, not a success icon
- AND no entry SHALL repeat its status as a second text or as an icon `title`

#### Scenario: WEB-HOME-06.06 -- Degraded-only attention shows the warning tone

- GIVEN the summary response contains five gateways, three healthy, and two attention entries whose statuses are `Degraded`
- WHEN the homepage renders
- THEN the status message SHALL be a warning alert that says two gateways need attention
- AND the progress bar SHALL use the warning variant
- AND the card header icon SHALL be the shared warning status icon
- AND the card SHALL NOT use the danger tone

#### Scenario: WEB-HOME-06.07 -- A failed gateway takes precedence

- GIVEN the summary response contains attention entries with the statuses `Degraded` and `Failed`
- WHEN the homepage renders
- THEN the status message, progress bar, and card header icon SHALL use the danger tone

#### Scenario: WEB-HOME-06.08 -- Fewer healthy gateways and no attention entries is unknown

- GIVEN the summary response contains five gateways, three healthy, and no attention entries
- WHEN the homepage renders
- THEN the status message SHALL say that three of five gateways are healthy
- AND it SHALL use the shared unknown appearance, not a success, warning, or danger color
- AND the progress bar SHALL use the default variant
- AND the card header icon SHALL be the shared unknown status icon
- AND the card SHALL NOT say that all gateways are healthy

#### Scenario: WEB-HOME-06.09 -- Only in-progress or unrecognized attention is unknown

- GIVEN the summary response contains attention entries whose statuses are `Provisioning` and `Initializing`
- WHEN the homepage renders
- THEN the status message SHALL say that two gateways need attention
- AND the status message, progress bar, and card header icon SHALL use the Unknown tone

#### Scenario: WEB-HOME-06.03 -- Gateway source failure is isolated

- GIVEN `GET /api/homepage/summary` fails
- WHEN the homepage renders
- THEN Gateway health SHALL show a localized unavailable state
- AND the card header icon SHALL be the shared unknown status icon
- AND the CTA, Learn and explore, and role-dependent card behavior SHALL remain usable

### Requirement: WEB-HOME-07 -- Platform Overview

Platform overview SHALL show a gateway status donut and an active-sandbox status donut. Each donut SHALL show the total in its center and status labels and counts in its legend. The BFF SHALL derive gateway and sandbox counts from authorized aggregate sources; the browser SHALL NOT combine paginated list pages to synthesize platform totals. The active-sandbox total SHALL be the replica-safe fleet total of `platform/gateway-managed-cluster-attribution.spec.md` GTW-ATTR-04, the same value that the operational dashboard shows (`platform/gateway-metrics-dashboard.spec.md` OBS-GMD-10). The idle sandbox count SHALL come from the control-plane attention gauges, read from the metrics source for control-plane and gateway series (OBS-GMD-09).

Each donut SHALL use the shared `StatusDonutChart` that `packages/operational-dashboard-ui` exports (WEB-OPS-16, `patterns/status-chart.md`), at its compact size. The homepage SHALL NOT keep its own chart component, a fixed chart size, or its own chart color map. Through the shared chart, each donut SHALL:

- measure its container with a resize observer and keep the legend inside the card without clipping;
- take each segment color from the shared chart status colors (`chartStatusColor`, `patterns/foundations/icon-status-tokens.md`) of the bucket's appearance, with no hex value;
- have a localized accessible title and a localized accessible description that names the chart and says that it shows the count by status;
- keep the PatternFly dark-mode chart text treatment, so the center total, subtitle, and legend text stay readable in the light and dark themes.

Each bucket SHALL take its appearance from the status vocabulary that the operational dashboard uses for the same resource:

- **Gateway status** buckets are gateway statuses, so they SHALL use the shared status mapping (`gatewayStatusAppearance`): for example `Running` is success, `Degraded` is warning, `Failed` is danger, `Pending` and `Provisioning` are info, and an unrecognized status is gray (the chart neutral color).
- **Active-sandbox status** buckets are sandbox lifecycle groups, so they SHALL use the Sandbox status appearances of WEB-OPS-16: `active` is success, `expiring` is warning, `orphaned` is danger, and `idle` is info. The homepage SHALL build the donut with the Sandbox status builder that `packages/operational-dashboard-ui` exports for its Sandbox status donut (`buildSandboxStatusData`) and SHALL NOT keep a second copy of the buckets, their appearances, or their labels.

Expiring, idle, and orphaned sandboxes are part of the active-sandbox total, so the `active` bucket SHALL be the total minus the expiring, idle, and orphaned counts, and never less than zero. The BFF SHALL send the `active` count that way, and the homepage SHALL compute it from the total and the lifecycle counts in the same way as the operational dashboard. The sum of the sandbox legend counts SHALL equal the center total (`patterns/status-chart.md`, "Keep the center total consistent with legend values"). When the lifecycle gauges are scraped at a different moment from the total and their sum is larger than the total, the `active` bucket is zero.

Each legend entry SHALL use the localized status donut legend text, for example `Running: 35` or `Expiring soon: 9`, and SHALL NOT show a raw response key. A gateway legend label is the API-supplied gateway status, as the gateway lists show it. A sandbox legend label is the localized lifecycle label of the operational dashboard: **Active**, **Expiring soon**, **Idle**, or **Orphaned**.

Each donut SHALL omit legend entries whose count is zero. When a donut total is zero, the section SHALL NOT draw a chart: it SHALL show the localized zero count in text, for example `0 gateways` or `0 active sandboxes`, and no legend. Legend text SHALL remain normal body-text size and SHALL NOT scale as the card or window grows.

When one platform-overview source fails, the affected chart or cluster section SHALL show a localized unavailable state while unaffected sections remain visible.

#### Scenario: WEB-HOME-07.01 -- Donut totals and legends match the response

- GIVEN the platform-overview response contains 42 gateways and 128 active sandboxes with distinct status counts
- WHEN an administrator opens the homepage
- THEN the gateway donut SHALL show 42 in its center
- AND the sandbox donut SHALL show 128 in its center
- AND every legend label and count SHALL match the response

#### Scenario: WEB-HOME-07.02 -- Partial platform data does not blank the card

- GIVEN the sandbox status source fails while gateway and cluster sources succeed
- WHEN an administrator opens the homepage
- THEN the sandbox chart SHALL show an unavailable state
- AND the gateway and cluster sections SHALL render their API-supplied values

#### Scenario: WEB-HOME-07.03 -- Zero counts are omitted

- GIVEN the platform-overview response reports a total of zero gateways and active sandboxes
- WHEN an administrator opens the homepage
- THEN the gateway and active-sandbox sections SHALL each show their localized zero count in text
- AND no donut chart and no gateway or active-sandbox status legend SHALL be rendered

#### Scenario: WEB-HOME-07.05 -- Donuts use the shared chart and status colors

- GIVEN the platform-overview response contains gateway counts for `Running`, `Provisioning`, `Degraded`, and `Failed`, and sandbox counts for `active`, `expiring`, `idle`, and `orphaned`
- WHEN an administrator opens the homepage in the light theme and then in the dark theme
- THEN both donuts SHALL render through the shared `StatusDonutChart`
- AND the `Running` and `active` segments SHALL use the success chart color, `Degraded` and `expiring` the warning color, `Failed` and `orphaned` the danger color, and `Provisioning` and `idle` the info color
- AND no segment color SHALL be a hex value
- AND each donut SHALL have a localized accessible title and description
- AND the center total and legend text SHALL be readable in both themes

#### Scenario: WEB-HOME-07.06 -- Sandbox legend counts add up to the center total

- GIVEN the active-sandbox total is 128, with 9 expiring, 5 idle, and 2 orphaned sandboxes
- WHEN an administrator opens the homepage
- THEN the sandbox donut SHALL show 128 in its center
- AND its legend SHALL show `Active: 112`, `Expiring soon: 9`, `Idle: 5`, and `Orphaned: 2`
- AND the BFF SHALL send the `active` count as 112

#### Scenario: WEB-HOME-07.04 -- Active sandboxes count every gateway

- GIVEN two API-server replicas each report active sandboxes of `3` and `1` for two gateways on one managed cluster and `2` for a gateway on another managed cluster
- WHEN the BFF builds the platform overview
- THEN the active-sandbox total SHALL be `6`

### Requirement: WEB-HOME-08 -- Cluster Availability

Platform overview SHALL show cluster availability as a healthy-cluster count, progress bar, and details for unhealthy clusters. The BFF SHALL derive total and healthy cluster counts and unhealthy-cluster details from authorized platform-inventory data. Cluster names, reasons, and status SHALL come from the response.

Every listed unhealthy cluster is unavailable, because the BFF lists a cluster only when its heartbeat is stale. Each unhealthy-cluster entry SHALL show its status with the shared `GatewayStatus` component for the shared `unavailable` status word, which the shared mapping gives the warning appearance (`patterns/foundations/icon-status-tokens.md`), and the localized **Unavailable** label. The API-supplied status string SHALL NOT choose the icon or color. The API-supplied reason SHALL appear as secondary text.

#### Scenario: WEB-HOME-08.01 -- Unhealthy cluster details are data driven

- GIVEN the platform-overview response reports five of six clusters healthy and one unreachable cluster
- WHEN an administrator opens the homepage
- THEN the progress SHALL show five of six
- AND the unhealthy cluster SHALL show the API-supplied name and reason
- AND the unavailable cluster icon SHALL use the warning status

#### Scenario: WEB-HOME-08.02 -- Cluster status does not depend on the raw API status

- GIVEN the platform-overview response lists one unhealthy cluster whose API status is `Ready`
- WHEN an administrator opens the homepage
- THEN that cluster SHALL show the warning icon and the localized **Unavailable** label
- AND it SHALL NOT show a success icon

### Requirement: WEB-HOME-09 -- Support Channel

The support-channel card SHALL render static localized channel content. The production Slack URL SHALL come from the shared external-link registry. The card SHALL NOT depend on BFF configuration or the homepage summary response.

#### Scenario: WEB-HOME-09.01 -- Support channel is always available

- GIVEN the homepage renders with or without gateway-summary data
- WHEN the homepage renders
- THEN the support card SHALL show the localized HyperShell support copy
- AND the action SHALL open the shared Slack channel URL from the external-link registry

### Requirement: WEB-HOME-10 -- Loading and Failure States

Each data-backed card SHALL render a stable loading state that avoids layout shift where practical. One failed source SHALL NOT blank the homepage. Every unavailable state SHALL be localized and explain that the card data cannot be loaded.

Every unavailable state SHALL keep its inline warning alert and SHALL offer a **Retry** `AlertActionLink` in place of telling the user to refresh the page (`patterns/error-recovery.md`). Retry SHALL refetch the query that feeds the section and SHALL be disabled while that query is fetching:

| Unavailable section | Query that Retry refetches |
| --- | --- |
| Gateway health (WEB-HOME-06) | The homepage summary query (`GET /api/homepage/summary`) |
| Gateway status chart, active-sandbox status chart, and cluster availability (WEB-HOME-07, WEB-HOME-08) | The platform-overview query (`GET /api/homepage/platform-overview`) |

One platform-overview refetch reloads every platform-overview section. When the refetch succeeds, each section whose data is now available SHALL render it. When it fails, the unavailable state SHALL stay. The platform-overview query is disabled for a user without `platform:admin` (WEB-HOME-05.02), so that user sees no platform-overview Retry and Retry never requests the route for that user.

The warning severity is an approved departure from the danger alert that `patterns/error-recovery.md` uses for API errors. One unavailable homepage section does not stop the user's task: the rest of the homepage stays usable, and each section summarizes data that the user can also open on its own page. Issue #1356 (implementation clarification 5) keeps the existing warning treatment for this reason.

The production Storybook stories for the homepage SHALL cover the loaded data, the loading state of the summary and platform-overview queries, the Gateway health unavailable state (summary query failed, with Retry), partial platform data, and the Gateway health Warning (degraded-only attention) and Unknown (fewer healthy gateways than the total, with no attention entries) tones (`patterns/foundations/state-coverage.md`, `patterns/status-summary.md`).

#### Scenario: WEB-HOME-10.01 -- Independent source failures

- GIVEN the summary route succeeds and the platform-overview route fails
- WHEN an administrator opens the homepage
- THEN the gateway and support cards SHALL render normally
- AND Platform overview SHALL show a localized unavailable state

#### Scenario: WEB-HOME-10.02 -- Gateway health retry refetches the summary

- GIVEN `GET /api/homepage/summary` failed and Gateway health shows its unavailable state
- WHEN the user activates **Retry** in that state
- THEN the homepage summary query SHALL be refetched
- AND **Retry** SHALL be disabled while the refetch is in flight
- AND when the refetch succeeds, Gateway health SHALL render the summary data

#### Scenario: WEB-HOME-10.03 -- Platform overview retry refetches the overview

- GIVEN an administrator's `GET /api/homepage/platform-overview` failed and Platform overview shows its unavailable states
- WHEN the administrator activates **Retry** in one of those states
- THEN the platform-overview query SHALL be refetched once
- AND every platform-overview **Retry** SHALL be disabled while the refetch is in flight
- AND the unavailable states SHALL NOT tell the user to refresh the page

#### Scenario: WEB-HOME-10.04 -- No platform-overview retry for a non-admin

- GIVEN a signed-in user without `platform:admin`
- WHEN the homepage renders
- THEN no platform-overview **Retry** action SHALL be shown
- AND the SPA SHALL NOT request `GET /api/homepage/platform-overview`

#### Scenario: WEB-HOME-10.05 -- Stories cover the loading and unavailable states

- GIVEN the production homepage Storybook stories
- WHEN a reviewer opens them
- THEN a Loading story SHALL show the stable loading state of every data-backed card
- AND a Gateway health unavailable story SHALL show the Gateway health warning alert with Retry while the other cards render

#### Scenario: WEB-HOME-10.06 -- Stories cover the Gateway health tones

- GIVEN the production homepage Storybook stories
- WHEN a reviewer opens them
- THEN a Gateway health warning story SHALL show degraded-only attention entries with the warning alert, progress bar, and header icon
- AND a Gateway health unknown story SHALL show fewer healthy gateways than the total, with no attention entries, in the shared unknown appearance and without the all-healthy message

### Requirement: WEB-HOME-11 -- Homepage Actions

The gateway-creation action SHALL navigate to `/gateways/new`. Gateway-list actions, including role-specific variants, SHALL navigate to `/gateways`. Dashboard actions SHALL navigate to `/dashboard`. Every action SHALL use the internal route registry and preserve normal browser behavior for modifier keys and middle-click navigation. Localized action wording SHALL identify the destination without binding the spec to exact link text.

#### Scenario: WEB-HOME-11.01 -- Primary actions navigate correctly

- GIVEN the homepage is rendered
- WHEN the user activates a gateway-creation, gateway-list, or dashboard action
- THEN the SPA SHALL navigate to the corresponding registry-backed route

### Requirement: WEB-HOME-12 -- Quick Create Gateway

Quick create SHALL create a real Gateway through the existing gateway operations application port. The BFF SHALL derive placement availability from connected registered clusters. A connected cluster advertising `provider/kind` SHALL take precedence and Quick Create SHALL submit `selector: ["provider/kind"]`. Otherwise, Quick Create SHALL submit IBM Cloud public placement that requires both `network/public` and `provider/ibm` and excludes `runtime/kata`.

Quick Create SHALL be hidden while placement availability is loading or unavailable. It SHALL NOT submit the public IBM intent merely as a silent fallback.

The Quick Create dialog SHALL describe the placement that will be used. When the Kind selector is used it SHALL state that the gateway will be created on the local Kind cluster with a generated name. For public IBM placement it SHALL state that the gateway will be created on IBM Cloud public with a generated name.

On success, the workflow SHALL invalidate gateway queries and navigate to the created gateway detail route. On failure, the modal SHALL remain open, show a useful localized error, and allow retry or cancel. A name-conflict response SHALL generate a new unique candidate and retry a bounded number of times.

#### Scenario: WEB-HOME-12.01 -- Quick create submits the Kind capability selector

- GIVEN the BFF reports a connected cluster advertising `provider/kind`
- WHEN the user activates Create gateway in Quick create
- THEN the placement intent SHALL use `selector: ["provider/kind"]`

#### Scenario: WEB-HOME-12.02 -- Quick create submits the intended public placement

- GIVEN the user activates Create gateway in Quick create
- WHEN the provision request is inspected
- THEN the placement intent SHALL require `network/public` and `provider/ibm`
- AND the intent SHALL exclude `runtime/kata`
- AND the request SHALL be sent through the gateway operations port

#### Scenario: WEB-HOME-12.03 -- Quick create is hidden without an eligible cluster

- GIVEN the BFF reports no connected cluster advertising `provider/kind` and no connected public IBM cluster without Kata
- WHEN the homepage renders
- THEN the Quick Create action SHALL NOT be shown

#### Scenario: WEB-HOME-12.04 -- Success navigates to the created gateway

- GIVEN Quick create receives a created gateway with id `gateway-17`
- WHEN the mutation succeeds
- THEN gateway queries SHALL be invalidated
- AND the SPA SHALL navigate to the gateway detail route for `gateway-17`

#### Scenario: WEB-HOME-12.05 -- Failure keeps the modal usable

- GIVEN the provision request fails
- WHEN the mutation settles
- THEN the modal SHALL remain open
- AND a useful localized error SHALL be shown
- AND retry and cancel SHALL remain available

#### Scenario: WEB-HOME-12.06 -- Dialog copy matches placement

- GIVEN the BFF reports a connected cluster advertising `provider/kind`
- WHEN the user opens Quick create
- THEN the dialog SHALL say that the gateway will be created on the local Kind cluster with a generated name

- GIVEN the BFF reports an eligible public IBM cluster without Kata
- WHEN the user opens Quick create
- THEN the dialog SHALL say that the gateway will be created on IBM Cloud public with a generated name

### Requirement: WEB-HOME-13 -- Quick Create Name Generation

Quick create SHALL generate a two-word, hyphenated, human-readable base name and add enough entropy to make accidental collision unlikely. Generation SHALL use a cryptographically secure random source and SHALL accept a deterministic generator for tests.

Before submission, the workflow SHALL reject a candidate that does not satisfy the existing gateway-name validation. It SHALL avoid a name already present in efficiently available known-gateway data and SHALL retry a bounded number of times for a conflict response. If uniqueness cannot be achieved, it SHALL stop and show a useful error without silently using a duplicate.

#### Scenario: WEB-HOME-13.01 -- Generated name has required shape

- GIVEN the deterministic test generator returns two words
- WHEN a candidate name is created
- THEN the name SHALL be lowercase, hyphenated, unique, and valid under the gateway-name contract

#### Scenario: WEB-HOME-13.02 -- Known collision is avoided

- GIVEN known gateway data already contains the generated candidate
- WHEN the workflow prepares a submission
- THEN a different valid candidate SHALL be generated

#### Scenario: WEB-HOME-13.03 -- Conflict retry is bounded

- GIVEN the API returns a name conflict for every generated candidate
- WHEN the retry limit is reached
- THEN no further request SHALL be sent
- AND a useful localized error SHALL be shown

### Requirement: WEB-HOME-14 -- External Link Registry

The web console SHALL keep production external URLs in one named registry. The HyperShell repository, OpenShell docs, OpenShell CLI installation, and every affected production external link SHALL be referenced through that registry. Test fixtures, generated code, and dependency code are excluded.

A static or unit check SHALL reject new literal production `https://` URLs outside the registry and allowed exclusion paths. External links SHALL open in a new tab only where established behavior requires it.

#### Scenario: WEB-HOME-14.01 -- Production external links use the registry

- GIVEN production source is scanned
- WHEN the external-link registry check runs
- THEN every affected external link SHALL resolve to a named registry entry

### Requirement: WEB-HOME-15 -- External Link Checker

The repository SHALL provide a command that verifies every URL in the external-link registry. The checker SHALL read the registry, follow redirects, try `HEAD` first and fall back to `GET`, use a realistic browser-like `User-Agent` when needed, apply a timeout, and use bounded concurrency. It SHALL fail with a non-zero exit code for any 4xx response, network error, or final non-2xx or non-3xx status. It SHALL print one concise result per URL and a final summary.

The command SHALL be documented in the existing command documentation and covered by tests with mocked HTTP requests and registry-integrity checks.

#### Scenario: WEB-HOME-15.01 -- Checker rejects a 404 result

- GIVEN the registry contains a URL whose final response is HTTP 404
- WHEN the checker runs
- THEN it SHALL report that URL as failed
- AND the command SHALL exit non-zero

#### Scenario: WEB-HOME-15.02 -- HEAD rejection falls back to GET

- GIVEN a registry URL rejects `HEAD` with HTTP 405 but returns HTTP 200 for `GET`
- WHEN the checker runs
- THEN the URL SHALL pass after one `GET` fallback

### Requirement: WEB-HOME-16 -- Verification

The implementation SHALL include focused tests for route changes, route-registry usage, role-dependent rendering, query gating, API-backed values, isolated unavailable states, Quick create, name generation, homepage announcements, external-link registry integrity, and link-checker status handling. The web-console format, architecture, lint, typecheck, unit-test, build, i18n, and Storybook checks SHALL pass.

#### Scenario: WEB-HOME-16.01 -- Required checks pass

- GIVEN the implementation is complete
- WHEN the web-console check command runs
- THEN format, architecture, lint, typecheck, unit-test, build, i18n, and Storybook checks SHALL pass

### Requirement: WEB-HOME-17 -- Homepage Announcement

The homepage announcement SHALL be controlled by an explicit application-owned static source. The source SHALL remain `null` when no announcement is needed, and publishing an announcement SHALL require assigning localized title and body message descriptors to that source. The source SHALL include maintainable instructions that explain how to publish and later hide an announcement.

The production Storybook story for the announcement SHALL use a scheduled-downtime example.

#### Scenario: WEB-HOME-17.01 -- No announcement is hidden

- GIVEN the announcement source is `null`
- WHEN the homepage renders
- THEN no announcement alert SHALL be rendered

#### Scenario: WEB-HOME-17.02 -- Configured announcement is visible

- GIVEN the announcement source contains localized title and body messages
- WHEN the homepage renders
- THEN an inline info alert SHALL appear above the homepage grid
- AND it SHALL show the configured title and body

## Non-Goals

- This specification does not move the dashboard-dedicated hostname root to the homepage.
- This specification does not add dashboard widgets to the homepage.
- This specification does not replace the full gateway provisioning page; Quick create is an additional shortcut.
- This specification does not make external-link availability a runtime page dependency.
