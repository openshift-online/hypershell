# Web Console Architecture

**Date:** 2026-08-05
**Status:** Active
**Applies to:** `components/web-console`, `packages/gateway-management-ui`, the browser-facing TypeScript SDK surface, and web-console build, test, deployment, and operations workflows

## Purpose

Define the technical architecture for a focused HyperShell console that lists, provisions, and connects to OpenShell gateways. This specification selects the implementation stack, establishes browser/server trust boundaries, and defines the evidence required for a secure, accessible, resilient, and maintainable console.

The web console SHALL also satisfy every applicable requirement in `standards/security/` and `standards/ui/`. This specification narrows implementation choices; it does not replace those standards.

## Architecture

```text
Browser
  HyperShell React single-page application host
  React Router + application shell + authentication integration
         │
         │ workspace package API and host adapters
         ▼
  Gateway management UI package
  PatternFly 6 + TanStack Query gateway workflows
         │
         │ same-origin HTTPS, session cookie, CSRF protection
         ▼
Web Console BFF
  Fastify static server + OIDC session + API proxy
         │
         │ server-side bearer token and trace context
         ▼
HyperShell REST API
         │
         ▼
PostgreSQL / Control Plane / Managed Clusters
```

In deployed environments, the browser SHALL communicate with the Backend-for-Frontend (BFF) on the same origin. The BFF SHALL own the OAuth/OIDC tokens, session, browser-facing security controls, static application delivery, and authenticated REST proxy. Initial local development MAY use the same `/api` browser contract through a Vite development proxy while the API server runs in its no-auth development mode. The React application SHALL NOT communicate directly with an OAuth token endpoint or persist bearer tokens.

The HyperShell React application SHALL be the standalone host for the canonical gateway management UI package. The host SHALL own product-level routing, the application shell, authentication/session integration, localization and TanStack Query provider instances, and deployment-specific API construction. The gateway management UI package SHALL own the gateway-domain pages and workflows and SHALL receive host services through explicit typed integration contracts.

## Selected Stack

| Concern                        | Selection                                               | Version line               |
| ------------------------------ | ------------------------------------------------------- | -------------------------- |
| Browser UI                     | React and React DOM                                     | 19.2                       |
| Language                       | TypeScript, strict mode                                 | 6.x                        |
| Routing/application framework  | React Router Framework Mode with SPA output             | 8.x                        |
| Development and build          | Vite                                                    | 8.x                        |
| Design system                  | PatternFly React                                        | 6.x                        |
| REST server state              | TanStack Query                                          | 5.x                        |
| Forms                          | React Hook Form                                         | 7.x                        |
| Runtime validation             | Zod                                                     | 4.x                        |
| Localization                   | React Intl / FormatJS                                   | 10.x                       |
| Unit and integration tests     | Vitest, Testing Library, `user-event`, MSW              | compatible stable releases |
| Component development          | Storybook React with Vite                               | 10.x                       |
| Browser automation             | Playwright                                              | 1.x                        |
| BFF runtime                    | Node.js LTS                                             | 24.x initially             |
| BFF framework                  | Fastify                                                 | 5.x                        |
| OIDC client                    | `openid-client`                                         | 6.x                        |
| Package manager                | pnpm                                                    | 11.x initially             |
| Formatting and static analysis | Prettier, ESLint flat config, typed `typescript-eslint` | compatible stable releases |

Direct dependency declarations SHALL use exact versions selected when the implementation or upgrade is committed. The version lines above define compatibility boundaries, not permission to use ranges in `package.json`. Every selected version and its complete resolved graph SHALL pass repository age, provenance, vulnerability, license, compatibility, and test gates. A newer major requires a deliberate specification update or an approved compatibility decision before adoption.

## Requirements

### Requirement: WEB-ARCH-01 -- Client-Rendered Application

The web console SHALL use React Router Framework Mode configured with `ssr: false`. Routes SHALL use route modules, lazy code splitting, route error boundaries, loading behavior, and document metadata provided by the selected framework. Production delivery SHALL support direct navigation and refresh of every application route without returning a false 404.

Server-side rendering, React Server Components, and a Next.js application SHALL NOT be introduced unless an accepted architecture decision identifies a concrete requirement that SPA mode cannot meet.

**Verification:** Inspect the React Router configuration and production artifact. Open, refresh, and recover from an injected failure on representative nested routes. Confirm that the client bundle does not contain server-only code or secrets.

#### Scenario: WEB-ARCH-01.01 -- Deep Link

- GIVEN an authenticated user opens `/gateways/{gateway_id}` directly
- WHEN the BFF receives the browser request
- THEN it SHALL return the SPA document
- AND React Router SHALL render the gateway route after checking session and resource access
- AND API and asset paths SHALL NOT fall back to the SPA document

### Requirement: WEB-ARCH-02 -- Gateway Management Experience

HyperShell SHALL provide one focused gateway management experience. The gateway collection at `/gateways` SHALL list every gateway visible to the authenticated user and provide gateway provisioning. Gateway details SHALL combine operational configuration with direct OpenShell console and CLI connection actions.

The API server SHALL scope gateway visibility by per-gateway RBAC RoleBindings and the platform:admin global role -- users see gateways where they have a `gateway:owner` or `gateway:viewer` binding, or ALL gateways if they have the `platform:admin` role (see [`security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md) for scope-aware filtering, platform:admin global access, and the UI pagination/search requirements, and [`platform/openshell-gateway-keycloak.spec.md`](../platform/openshell-gateway-keycloak.spec.md) for the Keycloak OIDC role bridge). The console SHALL present exactly the gateways the API returns without additional client-side filtering. The API SHALL remain the authorization boundary for every read and mutation; route presence and visible controls SHALL NOT grant access. Capability-based UI controls (such as delete actions for platform:admin users) MAY be introduced when the API exposes an authorization contract, without adding a separate `/admin` route hierarchy.

The masthead and browser page titles SHALL use HyperShell product branding and the shared product mark. OpenShell terminology SHALL identify gateways, consoles, and CLI connection workflows rather than the enclosing web application. The authenticated identity menu SHALL display the web console build version and the API server build version as non-interactive entries, so an operator can identify the exact deployed builds without shell or cluster access. Both versions SHALL be sourced from the allowlisted runtime configuration (see WEB-DPLY-02) and SHALL render an `unknown` placeholder when not stamped.

Resource collections SHALL use a shared PatternFly table pattern with client-side search, sortable data columns, result counts, pagination, responsive row presentation, and explicit empty and no-match states. API-backed pagination and filtering SHALL be used for the gateway collection to support platform:admin users viewing all gateways across the platform. The gateway list SHALL default to 20 items per page and allow selection up to 100 items per page. Selecting an items-per-page value SHALL reset the collection to its first page and request the selected page size from the authoritative data source. The gateway search input SHALL filter by gateway name or ID, be debounced for 300 milliseconds, and cancel in-flight requests when a new search is initiated.

The gateway collection SHALL expose the Created by column as an authoritative sortable column only to users with the `platform:admin` role. The console SHALL preserve this sort in URL collection state and request creator ordering from the API. The API SHALL order by the `created_by` value (a username, or a PlatformServiceAccount name; `platform/data-model.spec.md`, PLAT-DATA-36) before pagination so that each page is part of one globally ordered result set. For platform admins, generic gateway-list search SHALL also match the `created_by` value; the API SHALL apply that search before pagination and return an accurate total.

The gateway collection SHALL default to newest-first ordering. When the user has not chosen a sort, the API SHALL order the complete visible collection by creation time descending, with a stable secondary order by gateway identifier so that equal creation timestamps produce a deterministic order across pages. This default SHALL be applied before pagination so the first page contains the newest accessible gateways overall. A user-chosen sort (such as the Created by column) SHALL override the default while it is active, and clearing it SHALL restore newest-first. The API contract for this default order and its stable tiebreak is defined in WEB-API-01.

#### Scenario: WEB-ARCH-02.01 -- Sort Gateways by Creator

- GIVEN the gateway collection contains gateways created by different users
- WHEN the user sorts the Created by column
- THEN the console SHALL request the corresponding creator sort direction
- AND the API SHALL order the complete visible gateway collection by the `created_by` value before selecting the requested page
- AND the console SHALL preserve the creator sort field and direction in the collection URL

#### Scenario: WEB-ARCH-02.02 -- Gateways default to newest first across pages

- GIVEN the visible gateway collection spans several pages and the user has not chosen a sort
- WHEN the user opens the gateway list
- THEN the API SHALL order the complete visible collection by creation time descending before selecting the requested page
- AND the first page SHALL contain the newest accessible gateways overall
- AND gateways with equal creation timestamps SHALL appear in a stable order by gateway identifier so ordering does not vary between pages

Every resource collection page SHALL expose a PatternFly refresh action in the page heading. The icon-only action SHALL have a localized accessible label, indicate or disable itself while a refresh is active, refetch the collection through its query boundary, and preserve the user's current filter, sort, and pagination state.

The console SHALL expose these routes. `components/web-console/route-contract.json` SHALL declare the same set, and each page's behavior is defined by the listed specification.

| Route | Page | Defined in |
| --- | --- | --- |
| `/login` | Sign-in | WEB-AUTH-01 |
| `/` | Homepage; the operational dashboard on the dashboard host | [`homepage.spec.md`](./homepage.spec.md) WEB-HOME-01 |
| `/gateways` | Gateway collection with the provisioning action | This requirement |
| `/gateways/new` | Gateway provisioning | [`gateway-provision-placement.spec.md`](./gateway-provision-placement.spec.md) |
| `/gateways/:gatewayId` | Gateway detail | WEB-UIEX-03, WEB-UIEX-05 |
| `/dashboard` | Operational dashboard | [`operational-dashboard.spec.md`](./operational-dashboard.spec.md) |
| `/dashboard/provisioning` | Provisioning dashboard | [`provisioning-dashboard.spec.md`](./provisioning-dashboard.spec.md) |
| `/dashboard/inventory` | Platform inventory dashboard | [`platform/platform-inventory.spec.md`](../platform/platform-inventory.spec.md) |
| `/dashboard/reliability` | Reliability dashboard | [`reliability-dashboard.spec.md`](./reliability-dashboard.spec.md) |
| `/dashboard/usage` | Usage dashboard | [`usage-dashboard.spec.md`](./usage-dashboard.spec.md) |
| `/dashboard/adoption` | Adoption dashboard | [`adoption-dashboard.spec.md`](./adoption-dashboard.spec.md) |
| `/metrics` | Gateway metrics dashboard | [`platform/gateway-metrics-dashboard.spec.md`](../platform/gateway-metrics-dashboard.spec.md) |

Unsupported paths SHALL use the standard not-found experience so the route model remains unambiguous.

The `gatewayId` SHALL be included in gateway-detail query keys, mutations, authorization requests, breadcrumbs, and relevant telemetry dimensions. Route presence, separate shells, and hidden controls SHALL NOT be treated as authorization enforcement. The API SHALL independently authorize every operation and enforce the relationships and scope required by `standards/security/security.spec.md`.

**Verification:** Inspect route definitions and query keys. Confirm that the route definitions and `route-contract.json` match the route table, that `/gateways` is the only gateway collection and provides provisioning, and that an unknown path renders the not-found page. Refresh each resource collection and verify that its query reruns without resetting table state. Attempt unauthorized gateway reads and mutations by changing route parameters and request bodies; the server rejects the operation without exposing protected data.

### Requirement: WEB-ARCH-03 -- Source and Runtime Boundaries

Browser host, gateway management UI package, BFF, shared, generated SDK, and test code SHALL have explicit module boundaries and TypeScript configurations. Browser modules SHALL NOT import Node.js APIs, server environment access, OIDC tokens, session implementation, or server-only dependencies. BFF modules SHALL NOT import browser component code. The gateway management UI package SHALL NOT import application route modules, application-shell components, BFF modules, authentication/session implementations, deployment configuration, or the generated SDK.

TypeScript SHALL use strict checking. Browser and server compilation SHALL use modern ESM. Tests SHALL have a separate configuration so test globals and Node types do not leak into production browser code.

**Verification:** Run browser host, gateway management UI package, and server type checks independently, inspect build outputs, and use boundary lint rules or equivalent tests to reject prohibited imports.

### Requirement: WEB-PKG-01 -- pnpm Workspace

HyperShell JavaScript packages SHALL use one repository-root pnpm workspace. The workspace SHALL include `components/sdk-typescript`, `packages/gateway-management-ui`, `components/web-console`, the web-console BFF, and the web-console domain probes; use one root `pnpm-lock.yaml`; and use the `workspace:` protocol for internal package dependencies. The root `package.json` SHALL be private and SHALL declare an exact pnpm version in `packageManager`.

Repository JavaScript packages SHALL use pnpm only: no npm, Yarn, or Bun lockfile, no nested lockfile, and no per-package installation workflow. The isolated pnpm bootstrap manifest under `prefetch/pnpm` is not a workspace package and is outside this rule. `shamefullyHoist` SHALL NOT be enabled. Packages SHALL declare every dependency they import.

**Verification:** Run a clean root install, enumerate workspace projects, and inspect manifests and tracked files. Confirm that the web console resolves the local SDK through `workspace:` and that no npm, Yarn, or Bun lockfile exists outside `prefetch/pnpm`.

#### Scenario: WEB-PKG-01.01 -- Workspace SDK Consumption

- GIVEN the console declares the generated SDK as a workspace dependency
- WHEN a clean frozen install runs
- THEN pnpm SHALL resolve the repository SDK rather than a registry package
- AND a missing or incompatible local SDK version SHALL fail resolution

#### Scenario: WEB-PKG-01.02 -- Workspace Gateway Management UI Package Consumption

- GIVEN the web console declares the gateway management UI package as a workspace dependency
- WHEN a clean frozen install and production build run
- THEN the console SHALL resolve the repository gateway management UI implementation through its declared public exports
- AND a missing or incompatible local gateway management UI version SHALL fail resolution

### Requirement: WEB-PKG-04 -- Reusable Gateway Feature Package

The canonical gateway management interface SHALL live in the private `packages/gateway-management-ui` workspace package. The package SHALL expose an explicit, documented public surface for its gateway collection, gateway detail, and gateway provisioning pages and for the typed host integration contract they require. The standalone web console SHALL consume those public exports and SHALL NOT retain copied gateway page, mutation, query, table, dialog, or gateway-specific presentation implementations.

The gateway management UI package SHALL own:

- gateway application use cases, their entry-port contract, stable application values, driven gateway-port contract, and typed gateway-probe schemas and catalog;
- gateway and placement-cluster query keys, server-state queries, mutations, and cache invalidation behavior;
- gateway list, detail, provisioning, placement selection, rename, delete, connection, loading, empty, validation, error, success, and recovery presentation;
- canonical gateway-domain components and feature-scoped shared resource components; and
- the localized message descriptors used by those workflows.

The host SHALL own:

- application route declarations, route-parameter parsing, URL/history integration, and the product application shell;
- authentication, session, authorization bootstrap, BFF, API origin, SDK client construction, and the API, workflow-runtime, and domain-probe infrastructure adapters;
- the shared TanStack Query client and React Intl provider instances; and
- product-wide notifications, telemetry, feature flags, and runtime configuration unless an explicit package integration contract delegates a narrow behavior.

The package SHALL receive a purpose-shaped gateway application entry port and navigation behavior through typed props or a typed provider contract. Its application use-case factory SHALL receive an application-owned gateway control-plane port, a workflow-runtime port for time and invocation identity, and a typed domain-probe publisher. The gateway entry and driven ports SHALL express gateway tasks and stable application values, including the managed clusters available as gateway placement targets, rather than mirror SDK resources, transport DTOs, pagination, or a broad generated client. The host API adapter SHALL translate between the driven port and the generated gateway and managed-cluster SDK resources, including any reconciler-owned request defaults, and the host composition root SHALL wire the adapters into the package use cases. Every gateway use-case invocation and API dependency attempt SHALL publish the typed started and terminal facts required by `standards/ui/domain-observability.spec.md`. The package SHALL NOT import or construct the generated SDK, configure integrations through mutable module globals, assume a particular deployment origin, construct a second Query client, construct a second localization provider, or require a particular host router. Shared runtime libraries including React, React DOM, PatternFly, TanStack Query, and React Intl SHALL resolve to host-compatible singleton versions through peer dependency contracts or an equivalent workspace-enforced mechanism.

The internal package MAY expose TypeScript source to workspace consumers while it remains private and has one repository consumer. Publishing it to a registry or supporting external consumers SHALL require compiled JavaScript and declarations, explicit package exports, a versioning and deprecation policy, asset and CSS delivery contracts, compatibility testing against every supported host, and removal of consumer-specific source aliases or transpilation exceptions.

**Verification:** Build and test the gateway management UI package independently, inspect its public exports and dependency graph, and search both packages for duplicate gateway implementations and generated-SDK imports. Render its collection, detail, and provisioning pages in the standalone console through the public package API. Substitute a test gateway entry port and navigation adapter without React Router or a live BFF, and verify that gateway queries and mutations use the injected services and the host's Query client and localization context. Run every gateway application use case in isolation with a fake control-plane port, deterministic workflow runtime, and recording probe publisher; verify one workflow terminal fact and one dependency terminal fact for success, failure, and cancellation. Contract-test the host SDK adapter for DTO mapping, typed failures, pagination, cancellation, and reconciler-owned request defaults, and test the production probe publisher with two sinks plus a failing sink.

#### Scenario: WEB-PKG-04.01 -- Standalone Console Hosts the Gateway Management UI Package

- GIVEN the standalone console has constructed its SDK-backed gateway adapter, Query client, localization provider, and route adapter
- WHEN a user opens a gateway route
- THEN the route SHALL pass the gateway identifier and host integrations to the gateway management UI package
- AND the package SHALL render the canonical gateway workflow without creating competing provider or router state

#### Scenario: WEB-PKG-04.02 -- A Second Product Embeds Gateway Management

- GIVEN another React product uses compatible shared runtime dependencies and implements the documented gateway entry-port and navigation contracts
- WHEN it mounts a gateway management UI page within its own shell
- THEN the page SHALL use that product's navigation, localization, Query client, and gateway entry-port implementation
- AND it SHALL NOT require the HyperShell masthead, route tree, BFF implementation, or build-time source aliases

### Requirement: WEB-PKG-02 -- Reproducible and Defensive Resolution

The repository SHALL pin pnpm and all direct npm dependencies exactly. CI and container builds SHALL install with the committed lockfile in frozen mode. The workspace configuration SHALL enforce:

- one shared workspace lockfile;
- exact saved versions;
- strict peer dependency validation;
- failure on workspace dependency cycles;
- a minimum release age of 20,160 minutes (14 days), in strict mode;
- failure when registry publish time is absent;
- lockfile supply-chain verification rather than treating the lockfile as pre-trusted;
- blocking exotic transitive dependency sources;
- explicit allowlisting of dependency lifecycle/build scripts; and
- no broad package-name or scope exception to the release-age policy.

The repository dependency-age check (`scripts/check_dependency_age.py`) SHALL inspect every resolved package in `pnpm-lock.yaml` and every workspace importer. It SHALL accept only exact direct declarations, plus explicit `workspace:` references for local packages.

Any exception SHALL identify an exact package version and satisfy the repository exception policy. Integrity mismatches SHALL fail closed and SHALL NOT be bypassed without an independently verified, reviewable lockfile change.

The build SHALL NOT depend on Node's bundled Corepack. Developer tooling MAY use Corepack or another bootstrap mechanism, but CI and container builds SHALL install or copy the exact declared pnpm artifact through an immutable, reviewable mechanism.

**Verification:** Modify a manifest without updating the lockfile, introduce an undeclared import, request a too-new version, remove publish-time metadata in the policy test, and add an unapproved lifecycle script. Each case fails before build or merge. Run the dependency-policy unit tests and confirm that a deliberately too-new transitive dependency in `pnpm-lock.yaml` fails the repository check.

### Requirement: WEB-SDK-01 -- Browser-Compatible Generated SDK

The generated TypeScript SDK SHALL publish a modern ESM import and type declaration surface suitable for Vite and Node.js. It SHALL expose an injectable Fetch-compatible transport, a relative base URL, optional credentials/authentication behavior, typed errors, and `AbortSignal` support. Browser-facing modules SHALL NOT read `process.env` or require a bearer token.

The browser SHALL configure the SDK for same-origin `/api` requests with cookie credentials. The BFF SHALL add the server-held bearer token when proxying upstream. Generated source SHALL NOT be hand edited; generator templates or stable handwritten adapters SHALL own required behavior.

**Verification:** Build and import the SDK from both browser and BFF TypeScript configurations. Inspect the browser bundle for `process.env`, embedded API origins, tokens, and CommonJS-only shims. Cancel an in-flight route request and verify upstream cancellation where supported.

### Requirement: WEB-AUTH-04 -- No-Auth Development Mode

The UI MAY operate against an API server started with JWT authentication and authorization disabled. This mode SHALL be restricted to an explicit local/development environment, and the API SHALL remain bound to a loopback or otherwise isolated development interface. Shared, review, staging, and production deployments SHALL fail startup or readiness when authentication is disabled.

The browser SHALL retain the production-shaped relative `/api` contract. A Vite development proxy or a development-mode BFF SHALL forward requests to the configured local API origin and SHALL omit the bearer header. Authentication mode SHALL be selected and validated by trusted server or development-tool configuration; a browser-visible `VITE_*` flag SHALL NOT enable or disable authentication.

When routes need identity or capability data in no-auth mode, the development server MAY return an unmistakably synthetic development session with full development capabilities. Product code SHALL consume the same session interface used by authenticated deployments and SHALL NOT scatter no-auth conditionals through routes, components, or SDK calls.

No-auth execution SHALL NOT count as evidence for login, logout, session rotation or expiry, CSRF protection, role/capability enforcement, 401/403 recovery, or cross-resource authorization. Those behaviors SHALL use contract-faithful mocks in no-auth development and SHALL pass against an authenticated environment.

**Verification:** Start the documented local no-auth workflow and complete a representative gateway route without an authorization header. Attempt to start each non-development environment with authentication disabled and confirm that it fails closed. Search browser code and bundles for an authentication-bypass flag, and inspect test evidence so no-auth journeys are not labeled as authentication coverage.

### Requirement: WEB-AUTH-01 -- OIDC Backend-for-Frontend

Production authentication SHALL use OAuth 2.0 / OpenID Connect authorization code flow with PKCE through the BFF. The BFF SHALL validate issuer, client configuration, redirect URI, state, nonce, PKCE verifier, token response, and identity claims. Access and refresh tokens SHALL remain server-side and SHALL NOT be returned to browser JavaScript.

The concrete identity provider, issuer, client registration, scopes, claims mapping, logout behavior, and session lifetime SHALL be deployment configuration with validated startup requirements. The console SHALL fail startup or health readiness when required production authentication configuration is invalid.

**Verification:** Threat-model login, callback, refresh, logout, fixation, replay, redirect, and provider-failure paths. Search source maps, browser storage, DOM, URLs, logs, and network responses for tokens.

### Requirement: WEB-AUTH-02 -- Session and CSRF Protection

The browser session SHALL use an opaque, rotating identifier in a `Secure`, `HttpOnly`, host-only, `SameSite` cookie with the narrowest practical path and lifetime. A `__Host-` cookie name SHOULD be used where deployment constraints allow it. Session contents and OAuth tokens SHALL be stored server-side in a production-capable store that every BFF replica of the instance shares, so the cookie size does not depend on token size (`platform/oidc-integration.spec.md`, SEC-OIDC-09 and SEC-OIDC-13).

Every state-changing request SHALL require CSRF protection appropriate to the deployment, including origin validation and a server-validated token or equivalent robust mechanism. CORS SHALL default to same-origin only. Login SHALL rotate the session identifier; logout and terminal authentication failure SHALL revoke server-side session state and clear the cookie.

**Verification:** Attempt cross-site form, Fetch, replay, fixation, stale-session, and multi-replica requests. Inspect cookie attributes and confirm that JavaScript cannot read the session identifier.

### Requirement: WEB-AUTH-03 -- Browser Session Contract

The BFF SHALL expose a minimal browser session resource containing only display identity, locale preferences, expiry/re-authentication state, and server-derived capabilities needed to render the console. It SHALL NOT expose provider tokens or use browser-supplied roles as authorization evidence.

The React application SHALL distinguish unauthenticated, expired, forbidden, unavailable, and insufficient-resource-access states. Session expiry during work SHALL preserve unsent form state where safe and present a clear re-authentication path.

**Verification:** Exercise initial load and mid-task expiry for read, edit, create, and destructive flows. Confirm correct recovery without disclosing protected content from a previous session.

### Requirement: WEB-AUTH-05 -- Route Permission Gate

Every SPA route that needs a signed-in user or a role before its content loads SHALL use one shared route permission gate, which implements the `permission-gate` pattern (`specs/web-console/patterns/patterns/permission-gate.md`). The gate SHALL own the states and their presentation. Each route SHALL supply only its access rule, the name of the protected area, its signed-out explanation, its no-role explanation, and an optional next-action destination. The owning feature spec of each route defines these values; the table below lists the routes and their owning requirements. A route SHALL keep its access rule when it moves to the shared gate.

| Routes | Access rule | Owning requirement |
| --- | --- | --- |
| `/dashboard`, `/dashboard/cost`, `/dashboard/usage` | Any signed-in user | WEB-OPS-04, WEB-COST-02, WEB-USE-03 |
| `/dashboard/reliability`, `/dashboard/adoption`, `/metrics`, and `/` on the dashboard host | Dashboard operator: `dashboard:viewer` or `platform:admin` (WEB-OPS-04) | REL-DASH-04, ADO-DASH-01, OBS-GMD-07, WEB-OPS-04 |
| `/dashboard/provisioning`, `/dashboard/inventory` | Dashboard operator | FR-002a in `provisioning-dashboard.spec.md`, PLAT-INV-06 (gate exception: redirect instead of the no-role state) |
| `/admin/platform-policies` and every route under it | `platform-policy:admin` or `platform:admin`, answered by the policy access check | WEB-PADM-01 |
| `/platform-service-accounts` and every route under it | `gateway:creator` or `platform:admin` | WEB-PSA-01 |

The gate SHALL present exactly one of these states. Every state except Allowed SHALL render inside a filled page section as a full-size empty state with a level-1 heading:

| State | Condition | Presentation |
| --- | --- | --- |
| Checking | The session, or the route's own access check, has not resolved | A spinner whose accessible name says that access to the area is being checked |
| Access check failed | The session request, or the route's own access check, failed | A title that says the console couldn't check the user's access, a body that names the area and tells the user to try again or refresh the page, and a primary Try again action that repeats the failed request |
| Signed out | Authentication is enabled and the session is not authenticated | A title that asks the user to log in to view the area, the route's signed-out explanation, and a primary Log in action that opens the BFF login and returns the user to the current path and query |
| No role | The user is signed in and does not meet the route's access rule | A lock icon, a title that says the user doesn't have access to the area, the route's no-role explanation, and the route's next-action link when it has one |
| Allowed | The user meets the route's access rule, or the console runs in no-auth development mode (WEB-AUTH-04) and the route's rule admits that mode | The route content |

The gate SHALL fail closed. It SHALL render the route content only after the access decision resolves to Allowed. A pending, failed, or unknown decision SHALL NOT render the route content. The Signed out state SHALL apply only when the session reports that authentication is enabled; in no-auth development mode the gate SHALL NOT offer a login. While the session store is unavailable (SEC-OIDC-16, SEC-OIDC-16.02), the application shell's session-unavailable state replaces the route, and the gate SHALL NOT render the route content or offer a login.

A gated route SHALL NOT request its protected data before the gate resolves to Allowed. The route content, and every query that loads it, SHALL start only in the Allowed state.

The gate's text SHALL use the localized message catalogs and the `voice-and-tone` foundation. The action that starts sign-in SHALL use the "Log in" wording, not "Sign in". The `permission-gate` pattern records the approved wording of the shared states.

#### Scenario: WEB-AUTH-05.01 -- Session check in progress

- GIVEN a user opens a gated route
- AND the session request has not returned
- WHEN the route renders
- THEN the gate SHALL show the Checking state with a spinner whose accessible name names the area
- AND the route content SHALL NOT render
- AND the route SHALL NOT request its protected data

#### Scenario: WEB-AUTH-05.02 -- Session request fails

- GIVEN a user opens a gated route
- WHEN the session request fails
- THEN the gate SHALL show the Access check failed state
- AND the route content SHALL NOT render
- WHEN the user selects Try again
- THEN the console SHALL request the session again
- AND the gate SHALL show the state that matches the new result

#### Scenario: WEB-AUTH-05.03 -- Route access check fails

- GIVEN a signed-in user opens a platform policy route
- WHEN the policy access check fails with an error that is not a denial
- THEN the gate SHALL show the Access check failed state
- AND Try again SHALL repeat the policy access check

#### Scenario: WEB-AUTH-05.04 -- Signed-out user gets a login action

- GIVEN authentication is enabled and the session is not authenticated
- WHEN the user opens `/dashboard/usage?range=30`
- THEN the gate SHALL show the Signed out state
- AND the Log in action SHALL link to the BFF login with `return_to` set to `/dashboard/usage?range=30`

#### Scenario: WEB-AUTH-05.05 -- Signed-in user without the role

- GIVEN a signed-in user without `platform-policy:admin` or `platform:admin`
- WHEN the user opens `/admin/platform-policies`
- THEN the gate SHALL show the No role state with a lock icon and a level-1 heading
- AND the route content SHALL NOT render
- AND the console SHALL NOT request the policy list

#### Scenario: WEB-AUTH-05.06 -- Allowed user sees the route content

- GIVEN a signed-in user who meets the route's access rule
- WHEN the gate resolves
- THEN the route content SHALL render
- AND the route SHALL then request its data

#### Scenario: WEB-AUTH-05.07 -- No-auth development mode

- GIVEN the console runs in no-auth development mode
- WHEN the user opens `/dashboard/reliability` or `/platform-service-accounts`
- THEN the gate SHALL NOT show the Signed out state
- AND the route content SHALL render

**Verification:** Unit-test the shared gate in every state, including a failed session request that leaves the route content unrendered. For each gated route, test that no protected data request starts before the gate resolves to Allowed. Review the canonical `permission-gate` Storybook story for each state.

### Requirement: WEB-BFF-01 -- Same-Origin Static and API Service

The BFF SHALL use Node.js LTS and Fastify to provide:

- OIDC login, callback, logout, and session endpoints;
- an authenticated `/api/*` reverse proxy to the HyperShell REST API;
- the immutable built SPA assets and non-cacheable application document;
- liveness and readiness endpoints independent of authenticated product routes;
- security headers, request limits, structured logs, and trace propagation;
- explicit 404 behavior for unknown API, asset, and server routes; and
- the public docs navigations and web app manifest that need no session (`user-documentation.spec.md` WEB-UDOC-02, `hsctl-browser-terminal.spec.md` WEB-TERM-11), while every `/api/*` request keeps requiring a session.

The proxy SHALL use an allowlisted upstream origin, remove untrusted hop-by-hop and identity headers, set the server-held authorization header, impose timeouts and body limits, preserve safe API status semantics, and cancel upstream work after client disconnect where supported.

The production BFF SHALL forward the gateway management UI package's `/api/hypershell/v1/*` requests to the configured HyperShell API; a Vite development proxy SHALL NOT be the only working API path. The BFF SHALL validate or replace the browser correlation identifier, include it in structured request context, and propagate it upstream. Browser application routes SHALL share one route contract with the production BFF or have an automated parity test; a removed route SHALL NOT remain in a server allowlist and a newly declared route SHALL NOT return a server 404 on direct navigation or refresh.

**Verification:** Test routing precedence, header sanitation, correlation validation and propagation, timeouts, cancellation, large bodies, upstream failures, and SPA fallback behavior. Start the built production BFF against a recording API and complete a representative gateway list request through `/api/hypershell/v1/gateways`. Request `/`, `/gateways/new`, and a representative `/gateways/{id}` directly from the BFF and verify application HTML; verify unknown API, asset, health, and server paths do not receive the SPA document. Confirm that an arbitrary URL cannot turn the BFF into an open proxy.

### Requirement: WEB-DATA-01 -- Server-State Ownership

TanStack Query SHALL own REST response data, asynchronous request state, caching, invalidation, and mutations. Query keys SHALL be factories that include resource kind, resource identifier, and normalized request parameters. Mutation success SHALL update or invalidate only affected keys.

Gateway collection queries SHALL request exactly one authoritative API page and SHALL retain `page`, `size`, and `total` metadata. Search and sort values SHALL be normalized before entering both the application port and query key. Incremental gateway search SHALL debounce rapid input for 300 milliseconds so one typing burst produces one authoritative request. The default gateway collection experience SHALL NOT call an all-pages helper or loop until the API total has been loaded. Deciding whether to show the "Show only my gateways" switch (WEB-UIEX-07) SHALL likewise use the single authorized-set existence flag from the gateway list response (WEB-API-01) and SHALL NOT enumerate pages to determine whether another user's gateway exists. Related placement names for the visible page SHALL be resolved with at most one additional managed-cluster list request after non-empty cluster identifiers have been normalized and deduplicated. The collection SHALL NOT issue one managed-cluster request per gateway row.

Gateway placement searches SHALL debounce rapid input for 300 milliseconds and request exactly one authoritative managed-cluster API page for the normalized search value. Placement search and detail results SHALL remain fresh for 60 seconds so reopening the selector or remounting a placement name within that window does not issue another request. Search text SHALL retain literal semantics for API filter quotation, wildcard, and escape characters. The placement selector SHALL NOT call an all-pages helper or exhaust the managed-cluster collection before rendering. When more matching clusters exist than the returned page, the interface SHALL tell the user to refine the search rather than presenting the page as the complete result set.

React Router loaders MAY verify session and route access and prefill the Query client. Loader data and React Context SHALL NOT become competing REST caches. Redux, Zustand, MobX, or another global state store SHALL NOT be added until a recorded design decision demonstrates cross-route client-only state that React, URL state, and TanStack Query cannot manage clearly.

Query and mutation functions SHALL call application use cases through the narrow boundary in `standards/ui/hexagonal-architecture.spec.md`; they SHALL NOT call the generated SDK directly. TanStack Query remains the presentation-side owner of server-state policy and SHALL NOT be hidden behind a generic query port.

**Verification:** Inventory state ownership and query keys. Navigate between gateways and list views with different request parameters and confirm that cached data never crosses resource boundaries. With an API total larger than one page, verify initial render issues one gateway list request, page/search/sort changes issue one request for the normalized state, Back/Forward restores that state, and an inconsistent response is surfaced rather than presented as a complete collection. Cold-render the maximum gateway page with distinct managed-cluster identifiers and confirm placement resolution issues one managed-cluster list request and no per-cluster get requests. Repeat with duplicate identifiers and confirm they are deduplicated. A missing cluster or failed placement batch SHALL preserve the gateway rows and render their placement values as unavailable.

### Requirement: WEB-DATA-02 -- URL and Local State

Pagination, filtering, search, sorting, the "Show only my gateways" ownership filter, selected gateway, and other shareable view state SHALL be encoded in validated URL path or search parameters. Ephemeral interaction state SHALL remain local to the narrowest component. Context SHALL be limited to stable cross-cutting services such as session, locale, feature flags, and the Query client.

Sensitive values, server response caches, bearer tokens, and unsanitized operational data SHALL NOT be persisted in `localStorage`, `sessionStorage`, URL parameters, or an initial service-worker cache.

**Verification:** Copy and reopen representative list URLs, use browser back/forward navigation, switch users in one browser profile, and inspect browser storage and cache contents.

### Requirement: WEB-DATA-03 -- Retry, Refresh, and Cancellation

Queries SHALL have explicit freshness and retry policies by data class. The client SHALL NOT retry authorization, validation, conflict, or other deterministic 4xx responses. Mutations SHALL NOT retry automatically unless the operation is proven idempotent. Network and eligible 5xx query retries SHALL be bounded, use backoff, and expose final recovery guidance.

Resources in non-terminal lifecycle states MAY use bounded adaptive polling while the document is visible. Polling SHALL pause or slow when hidden, stop at terminal state, recover after reconnect, and avoid refetching unrelated resources. Global polling SHALL NOT be used. SSE or WebSocket dependencies SHALL wait for an authenticated API event contract.

Route changes and component disposal SHALL cancel obsolete requests with `AbortSignal` where supported.

Each request path SHALL have one explicit retry owner. A TanStack Query `AbortSignal` SHALL propagate through the application use case and API port to the generated SDK.

**Verification:** Simulate offline, reconnect, tab hiding, 400, 401, 403, 409, 429, 500, timeout, and slow cancellation. Inspect request count and user-visible state.

### Requirement: WEB-DATA-04 -- Forms and Runtime Validation

Nontrivial forms SHALL use React Hook Form with Zod schemas and PatternFly form components. A form's Zod schema SHALL integrate through the React Hook Form resolver as the single client-side schema-validation path; a successful `handleSubmit` callback SHALL consume resolver output without parsing the same values again. Zod SHALL validate untrusted browser/runtime shapes where compile-time TypeScript types provide no runtime guarantee. The API remains authoritative for domain rules and authorization.

Validation SHALL occur at submit and appropriate blur/interaction boundaries rather than producing disruptive errors for every keystroke. Forms SHALL preserve user input across recoverable failures, prevent accidental duplicate submission, focus or summarize errors accessibly, and map server field and global errors without exposing sensitive details.

Destructive and conflicting changes SHALL follow the interaction and recovery requirements in `standards/ui/`.

**Verification:** Exercise keyboard-only entry, server/client validation disagreement, duplicate submission, network failure, version conflict, session expiry, cancellation, and successful resubmission. Lint presentation components against direct schema `safeParse` calls and inspect form setup for a resolver.

### Requirement: WEB-DATA-05 -- Shared Typed URL State

Every route that keeps collection or tab state in URL search parameters (WEB-DATA-02, `patterns/url-state-persistence.md`) SHALL read and write that state through one shared, typed URL-state module of the web console. A route or feature declares each of its parameters to the module, with its name, its accepted values, and its default. A route SHALL NOT read a raw search parameter value into collection or tab state without the module. The owning spec of each route lists the route's parameters, accepted values, and defaults.

The module SHALL supply one parser for each kind of value:

| Kind | Accepted values |
| --- | --- |
| Enumeration (tab, filter, sort field, sort direction) | One of the declared values |
| Page | An integer from 1 to 999999999 |
| Page size | One of the collection's declared page-size options |
| Text (search, typeahead selection) | Text of at most the declared maximum length. Each text parameter SHALL declare a maximum of at most 128 characters, and at most the length that the API adapter sends for it |

A missing, unknown, malformed, or over-long value SHALL fall back to the parameter's default. The console SHALL NOT shorten an over-long value and use the result. With these limits every request URL that a collection sends stays shorter than 2 KiB (`standards/ui/trust-performance.spec.md` UIS-PERF-02 rule 1).

When the module writes state, it SHALL omit every parameter that equals its default and SHALL keep the parameters it does not own, for example the parameters of another collection on the same page. A change to the search text, a filter, the sort, or the page size SHALL return that collection to page 1.

When a page shows more than one URL-addressable collection, or is a detail page that shows a collection, each collection's parameters SHALL use a prefix: the collection's prefix, a hyphen, then the parameter name (for example `access-search` and `access-page`). The detail page's `tab` and `attention` parameters have no prefix. A change to one collection SHALL NOT change the parameters of another.

A change to the search text or a filter, including clearing the filters, SHALL replace the current history entry, so typing does not add one entry per keystroke. A change to the selected tab, the sort, the page, or the page size SHALL add a history entry, so browser Back returns to the previous tab, sort, or page.

**Verification:** Unit-test each parser with missing, valid, unknown, malformed, and over-long values. For each route that keeps URL state, open URLs with invalid and over-long values and confirm the defaults and the request URLs. Type into a search, change a filter, change the page and the tab, and confirm the history entries with browser Back.

#### Scenario: WEB-DATA-05.01 -- An over-long search parameter falls back to the default

- GIVEN a shared link to a gateway detail page with `tab=user-access` and an `access-search` of 3000 characters
- WHEN the page loads
- THEN the User access tab SHALL request the access list with no search
- AND the search input SHALL be empty
- AND every request URL SHALL be shorter than 2 KiB

#### Scenario: WEB-DATA-05.02 -- Filters replace history and paging adds history

- GIVEN a user is on page 1 of a collection with no search
- WHEN the user types a three-character search
- THEN the URL SHALL contain the search and the browser history SHALL contain no new entry
- WHEN the user then opens page 2 and selects browser Back
- THEN the collection SHALL show page 1 with the same search

#### Scenario: WEB-DATA-05.03 -- Prefixed parameters keep collections independent

- GIVEN a gateway detail URL with `sa-page=2` and `access-page=3`
- WHEN the user sorts the User access table by Name
- THEN the URL SHALL keep `sa-page=2`
- AND the User access table SHALL return to page 1, so the URL SHALL no longer contain `access-page`

#### Scenario: WEB-DATA-05.04 -- A tab change adds a history entry

- GIVEN a user on the Overview tab of a platform policy
- WHEN the user selects the Audit findings tab and then selects browser Back
- THEN the Overview tab SHALL be selected

### Requirement: WEB-UIEX-01 -- PatternFly-First Presentation

The implementation SHALL follow `standards/ui/patternfly.spec.md`. It SHALL use PatternFly 6 packages from a compatible release set and install optional PatternFly packages only when a feature consumes them. CSS Modules MAY fill product-specific layout or presentation gaps using PatternFly semantic tokens and logical properties.

Tailwind, Bootstrap, Material UI, Chakra UI, another general-purpose component system, Sass, and a CSS-in-JS styling system SHALL NOT be introduced. Charts, terminals, editors, and other specialized widgets MAY be added only with a concrete feature, accessibility review, bundle assessment, and documented PatternFly integration. The `hsctl` browser terminal (`hsctl-browser-terminal.spec.md` WEB-TERM-12) is admitted on these terms.

**Verification:** Inspect dependencies, imports, rendered class names, tokens, and CSS. Map every custom component to the admission evidence required by the PatternFly standard.

### Requirement: WEB-UIEX-02 -- Shared Component Evidence

Canonical shared components SHALL have discoverable Storybook stories for applicable default, loading, empty, error, permission, overflow, localization, responsive, and interaction states. Gateway-domain stories SHALL import the canonical gateway management UI package public surface rather than a copied or private console implementation. Storybook SHALL be a development and verification surface, not a separately deployed production dependency unless explicitly required.

React components SHALL be implemented semantically and tested through user-observable behavior. Tests SHALL NOT depend primarily on implementation details, internal component state, or snapshots of large markup trees.

**Verification:** Compare the shared component inventory with stories and interaction tests. Run component accessibility checks and manually verify representative keyboard, screen-reader, zoom, touch, reduced-motion, RTL, and long-content states.

### Requirement: WEB-UIEX-03 -- Gateway Connection Experience

The gateway landing page SHALL make the shortest useful OpenShell workflow available. Every visible gateway SHALL provide its name, readiness, placement cluster, creation date and time, endpoint, a link to gateway details, and a row actions menu. The row actions menu SHALL provide the gateway-console link, a copyable `openshell gateway add` command, gateway renaming, and gateway deletion. Copying from the menu SHALL produce visible success or failure feedback. When the gateway table reflows into its narrow responsive presentation, each row's actions trigger SHALL remain in the top-end corner rather than become a trailing content row. The same console, CLI connection, rename, and delete capabilities SHALL remain available on the gateway detail page. The gateway detail page SHALL organize these capabilities into the tabbed experience defined in `WEB-UIEX-05`. The login command SHALL appear in `Connection`, service-account management SHALL appear in `Service accounts`, and operational values SHALL appear in `Details`. Rename and delete SHALL be grouped in a PatternFly Actions dropdown at the far right of the header so infrequent management operations do not compete with connection workflows, and the Open gateway console action SHALL remain a header action.

Gateway renaming SHALL use the existing `PATCH /gateways/{id}` contract and send only the trimmed `name` field. Both rename entry points SHALL use the same required-field validation, prevent unchanged or duplicate submission, preserve user input with recovery guidance on failure, update gateway detail and breadcrumb cache state, invalidate the collection, and provide visible success feedback.

The rename dialog SHALL keep its submit action disabled while the trimmed name is empty or equals the current gateway name, because the console knows the request cannot succeed or nothing would change (`patterns/form-section.md`, disabled submit). While the submit action is disabled for one of these reasons, visible helper text next to the name field SHALL say what is missing: enter a required name, or enter a new name. The text SHALL NOT be only a tooltip or only screen-reader text, and it SHALL go away when the name is valid and changed.

Both rename entry points (the row actions menu and the detail header Actions dropdown) SHALL disable the rename action -- rather than hide it -- with an accessible explanation (tooltip) when the gateway's advertised `can_edit` capability is false (the caller is a plain user, i.e. not a `gateway:owner` or `gateway:admin`; see platform `gateway-access-management.spec.md` GTW-ACC-01). A gateway whose `can_edit` is absent or true SHALL leave the action enabled. This mirrors the server authorization; the API remains authoritative and SHALL still reject an unauthorized `PATCH` with `403`.

Gateway deletion SHALL use the existing `DELETE /gateways/{id}` contract. Both delete entry points SHALL present the same explicit confirmation before commitment, prevent duplicate submission while deletion is pending, preserve the confirmation with recovery guidance on failure, and provide an accurate success notification after deletion. Successful deletion from a detail page SHALL return the user to the gateway collection and invalidate both collection and deleted-detail query state.

Both delete entry points (the row actions menu and the detail header Actions dropdown) SHALL disable the delete action -- rather than hide it -- with an accessible explanation when the gateway's advertised `can_delete` capability is false (the caller is neither a `gateway:owner` nor a `platform:admin`; see platform `gateway-access-management.spec.md` GTW-ACC-01). A gateway whose `can_delete` is absent or true SHALL leave the action enabled. This mirrors the server authorization rather than replacing it; the API remains authoritative and SHALL still reject an unauthorized `DELETE` with `403`.

The `Connection` tab SHALL show this OpenShell CLI installation command in a code block:

```bash
curl -LsSf \
  https://raw.githubusercontent.com/openshift-online/hypershell/main/scripts/install-openshell.sh \
  | OPENSHELL_VERSION=v<gateway-version> sh
export PATH="$HOME/.local/bin:$PATH"
```

The installer SHALL download only the CLI archive from the selected NVIDIA
release and verify its SHA-256 checksum before installation. It SHALL install
the CLI in `~/.local/bin` without starting a local gateway. It SHALL reject an
unsupported platform, invalid version, missing checksum, or checksum mismatch.
The command SHALL add the install directory to the current shell PATH.

The command SHALL use the read-only `gateway_version` value that the control
plane reconciles from the gateway runtime. It SHALL encode the version as a safe
shell argument. Before it sets `OPENSHELL_VERSION`, it SHALL remove the first
hyphen and all text after that hyphen from the reported version. For example,
`v0.0.109-rh9a8f8` SHALL become `v0.0.109`. It SHALL NOT require an installed
OpenShell CLI or `jq`. The installation prerequisite and its code block SHALL
appear before the one-time setup commands. The `openshell gateway add` command
SHALL be in the same code
block as the provider setup commands and SHALL appear before those provider
commands. All command code blocks in the `Connection` tab SHALL use the same
shared component and shell syntax highlighting. The installation code block
SHALL not show line numbers. A small link named `View installation
documentation` SHALL remain below the code block and SHALL open the NVIDIA
OpenShell installation documentation in a new tab. The UI SHALL not show the
installation prerequisite, its documentation link, or its command until the
gateway is ready to connect and has a reconciled version. A gateway is ready to
connect only when its phase is `Running` and its endpoint is available.

The generated command SHALL include the gateway name, OIDC issuer, OIDC client ID, OIDC audience, and endpoint. Values SHALL be encoded as safe shell arguments before being presented for copying. Copy controls SHALL have an accessible name and visible success feedback, and the full command SHALL remain available at narrow widths without causing page-level horizontal overflow.

Preview placeholders MAY be used while the API contract is under development, but they SHALL be isolated to explicit Storybook, test, or development fixtures and clearly removable. Production data mappers SHALL preserve missing connection values as unavailable and SHALL NOT replace them with a preview gateway's endpoint, console URL, issuer, client ID, or audience. Production connection values SHALL come from an authorized server response and SHALL NOT be inferred from unrelated deployment fields or embedded as build-time environment constants. Console and CLI controls SHALL be absent or disabled with truthful explanation until all values required by that action are available.

Gateway status presentation SHALL use an explicit bounded mapping and the compact inline status pattern used by Red Hat Hybrid Cloud Console: a semantic icon or inline progress indicator followed by visible plain text, without a label or chip container. Ready, Running, and other success states SHALL use the PatternFly semantic success status and its brand success-green token, not the non-status green palette; known failure states SHALL use their defined error or warning semantics; pending or transitional states SHALL use neutral or informational semantics; and unknown, absent, or unrecognized values SHALL use gray. Status text SHALL remain visible so color is never the only carrier.

While the active gateway collection page contains a gateway whose lifecycle is pending, transitional, or not yet initialized, the UI SHALL poll that page with one list request approximately every five seconds. It SHALL also use a bounded polling window when a settled routed Gateway waits for its console address or reconciled runtime version. It SHALL NOT issue one polling request per row or poll inactive pagination requests. The gateway detail page SHALL use the same rules and interval for its selected gateway. Rapid polling SHALL stop when no Gateway needs these updates, when the bounded window ends, when the owning view unmounts, or while the document is in the background.

**Verification:** Exercise the landing and detail experiences with zero, one, many, long-named, unauthorized, and unavailable gateways. Verify this command order: OpenShell installation, gateway registration, and provider setup. Verify that gateway registration and provider setup use one code block. Verify that all command code blocks use the same component and shell syntax highlighting. Verify that the installation command uses the reconciled runtime version, removes a postfix that starts with `-`, does not call `openshell` or `jq`, uses the specified continuation lines, and has no line numbers. Verify that the installation documentation link has the specified name, size, destination, and new-tab behavior. Give a `Provisioning` gateway an endpoint and version and verify that the installation prerequisite, documentation link, and command are absent. Give a `Running` gateway an endpoint but no version and verify the same result. Then publish the version and verify that bounded polling shows the command without a manual refresh. Feed an API gateway with every connection field absent and verify that no preview URL or command appears in the production-composed page. Exercise every documented gateway status plus an unrecognized future value and verify semantic inline indicators with visible text and no label or chip container. Return an uninitialized lifecycle followed by Pending, Provisioning, and Running responses; verify the active collection page uses one periodic list request, detail uses one periodic detail request, each view updates to Running without user input, and polling then stops. Verify inactive pages and background documents do not poll. Verify creation dates and times are localized to the second in the browser's time zone, with the time zone shown (WEB-GLIS-02, WEB-I18N-01), and sort through the API's creation-timestamp field. Copy and execute representative safe commands, inject shell metacharacters into every source field, verify the console destination, and test keyboard, screen-reader, zoom, and narrow viewport behavior. At the responsive table breakpoint, verify the row actions trigger occupies the top-end action-cell position and does not appear below the labeled row values.

### Requirement: WEB-UIEX-06 -- Platform Admin Gateway List

Users with the `platform:admin` role SHALL see all gateways in the platform through the gateway collection view. The gateway list SHALL use server-side pagination with API-backed filtering to efficiently handle large gateway collections.

The gateway list SHALL:

- Display all gateways visible to the authenticated user (scoped per RBAC as defined in `security/rbac-enforcement.spec.md`)
- Default to newest-first ordering (creation time descending with a stable secondary order by gateway identifier) when the user has not chosen a sort, as defined in WEB-ARCH-02 and WEB-API-01
- Offer a "Show only my gateways" ownership filter under the conditions defined in WEB-UIEX-07
- Default to 20 items per page
- Allow page size selection up to 100 items per page
- Include a search input that filters by gateway name or ID
- Debounce search input for 300 milliseconds
- Cancel in-flight search requests when new search input is received
- Display total gateway count across all pages
- Show pagination controls (page number, previous/next, items per page selector)
- Render the delete action on every visible gateway row, enabled only where the gateway's `can_delete` capability is true (the caller is a `gateway:owner` or `platform:admin`) and otherwise disabled with an accessible explanation
- Require confirmation via a modal dialog before deleting any gateway
- Display a platform:admin indicator (badge or status) when the user has this role

Platform administrators (and gateway owners, for gateways they own) SHALL be able to delete a gateway from the list view; the console SHALL gate the affordance on the gateway's `can_delete` capability as defined in WEB-UIEX-03. The delete action SHALL:

- Trigger a confirmation modal with the gateway name
- On confirmation, call `DELETE /api/hypershell/v1/gateways/{id}`
- On success, remove the gateway from the list and display a success notification
- Invalidate the gateway collection query to refresh the list
- Handle failures with clear error messaging and recovery guidance

The list SHALL additionally support selecting several gateways and deleting them together through the bulk selection and bulk-delete action defined in WEB-UIEX-08. The per-row delete action defined here and the bulk-delete action SHALL share the same per-gateway deletion workflow, confirmation discipline, and API authorization.

**Verification:** Authenticate as a platform:admin user with 100+ gateways in the system. Verify the list displays 20 items by default, search filters results with 300ms debounce, pagination controls work correctly, total count is accurate, and delete actions are enabled and functional. Verify rapid search input cancels previous requests. Authenticate as a non-admin user and verify the list shows only owned/viewable gateways, the delete action is enabled on gateways they own, and the delete action is disabled with an accessible explanation on gateways they can only view.

#### Scenario: WEB-UIEX-06.01 -- Platform admin sees all gateways with pagination

- GIVEN user A has `platform:admin`
- AND there are 50 gateways in the platform owned by various users
- WHEN user A navigates to the gateway list page
- THEN all 50 gateways are accessible through pagination
- AND the page shows "Showing 1-20 of 50"
- AND pagination controls allow navigation to additional pages

#### Scenario: WEB-UIEX-06.02 -- Platform admin searches for a gateway

- GIVEN user A has `platform:admin`
- AND there are 100 gateways in the platform
- WHEN user A types "prod" in the search input
- THEN the input is debounced for 300ms
- AND only one API request is sent after the debounce period
- AND only gateways matching "prod" in name or ID are displayed
- AND the total count reflects filtered results

#### Scenario: WEB-UIEX-06.03 -- Platform admin deletes a gateway from list

- GIVEN user A has `platform:admin`
- AND user A is viewing the gateway list
- WHEN user A clicks the delete action for gateway "test-gw-1"
- THEN a confirmation modal appears with the gateway name
- WHEN user A confirms deletion
- THEN `DELETE /api/hypershell/v1/gateways/test-gw-1` is called
- AND on success, the gateway is removed from the list
- AND a success notification is displayed
- AND the list is refreshed

#### Scenario: WEB-UIEX-06.04 -- Non-admin delete is gated by per-gateway ownership

- GIVEN user A has `gateway:owner` on gw-1 and `gateway:viewer` on gw-2
- AND user A does NOT have `platform:admin`
- WHEN user A views the gateway list
- THEN user A sees gw-1 and gw-2
- AND the delete action for gw-1 (where `can_delete` is true) SHALL be enabled
- AND the delete action for gw-2 (where `can_delete` is false) SHALL be disabled with an accessible explanation
- AND the server SHALL reject a delete of gw-2 by user A with `403` regardless of the affordance

### Requirement: WEB-UIEX-07 -- Show Only My Gateways Filter

The gateway list SHALL offer a "Show only my gateways" ownership filter so a user who can see gateways owned by other people can focus on the gateways they own without losing access to the full authorized list. "My gateways" means gateway ownership (the signed-in user holds `gateway:owner` on the gateway, per `platform/gateway-access-management.spec.md`); it does not mean ownership of the cluster hosting the gateway.

**Presentation.** The filter SHALL be a PatternFly `Switch` (an on/off control), not a single-item toggle-button group, placed in the collection toolbar on its own row below the list's filtering controls (see **Toolbar placement**). The switch SHALL carry the localized visible label "Show only my gateways" as its accessible name, SHALL expose its boolean on/off state to assistive technology, and SHALL support accessible keyboard and screen-reader behavior per `standards/ui/accessibility.spec.md`. It SHALL default to off (showing every gateway the user is authorized to see). The control SHALL read as a persistent setting that stays enabled, not as an action the user performs. The implementation-intent mockup and its off and on design-review states are the `Loaded` and `OwnershipFilterOn` stories in `specs/web-console/mockups/gateways/gateway-list.stories.tsx` (mockup `specs/web-console/mockups/gateways/gateway-list.tsx`).

**Toolbar placement.** The collection toolbar SHALL use PatternFly toolbar layout arranged as two rows that follow the Red Hat Hybrid Cloud Console (console.redhat.com) Clusters list layout. The first row SHALL lead with the bulk selection control (WEB-UIEX-08) at its leading edge, followed by the search input, any other list filters, the bulk-delete action (WEB-UIEX-08), the primary Provision gateway action, and pagination, with PatternFly toolbar spacing. The "Show only my gateways" switch SHALL occupy a second row directly below the first row, horizontally aligned with the toolbar's filtering controls and the surrounding list content. The layout SHALL use PatternFly layout components and semantic spacing tokens and SHALL NOT use manual position offsets. The switch track and its label SHALL be centered relative to each other as provided by the PatternFly `Switch`. The two rows SHALL stay usable at narrow viewport widths and at increased browser zoom without content overlap and without unintended extra wrapping. When the switch is hidden under the conditional-visibility rules below, the toolbar SHALL NOT render an empty second row. The toolbar SHALL remain one coherent surface so that the row selection and bulk actions compose with these rows instead of adding a competing toolbar.

**Filter behavior.** When enabled, the list SHALL show only gateways the signed-in user owns, matched by the user's stable identity against the gateway's authoritative owner (`gateway:owner`) bindings, never by display name. The console SHALL request this ownership filter from the API so the server applies it before pagination and returns matching results and an accurate total and page count (WEB-API-01); the console SHALL NOT filter an already-paginated page on the client (consistent with WEB-ARCH-02). Changing the switch SHALL reset the collection to its first page. The filter SHALL combine with the active search, other filters, and the current sort, and its state SHALL be encoded in URL collection state per WEB-DATA-02 so the view is shareable and restored on reload.

**Conditional visibility.** The switch SHALL be shown only when the user's full authorized gateway list contains at least one gateway the user does not own, determined before search, optional filters, and the ownership filter itself. The console SHALL base this decision on the API existence flag defined in WEB-API-01 and SHALL NOT enumerate every page to decide (WEB-DATA-01, `standards/ui/trust-performance.spec.md`). The switch SHALL be hidden when every accessible gateway belongs to the signed-in user or the accessible list is empty. A user who can see only other people's gateways SHALL still see the switch, and enabling it SHALL present a localized empty state that explains the result and lets the user turn the filter off. The switch SHALL remain visible while enabled so the user can restore the full authorized list.

**Authorization boundary.** The ownership filter and its visibility flag SHALL operate only over the caller's authorized gateways and SHALL NOT reveal the existence of gateways the user is not authorized to see (`security/rbac-enforcement.spec.md`, SEC-RBAC-10). Filtering SHALL NOT change access permissions; the API remains the authorization boundary.

**Owned is a subset of accessible.** The set of gateways the user owns SHALL exclude soft-deleted gateways, so it is always a subset of the user's accessible (non-deleted) authorized gateways (WEB-API-01). A gateway whose `gateway:owner` binding is still live but whose gateway row is soft-deleted SHALL NOT count as owned. The switch's conditional visibility (whether the accessible list contains at least one gateway the user does not own) SHALL be derived from this invariant, so a soft-deleted gateway never corrupts the switch: a user who still has other visible gateways SHALL still see the switch.

**Verification:** With gateways spanning several pages, verify the switch is visible when another user's gateway exists only on a later page and hidden when all accessible gateways belong to the signed-in user. Verify the control renders as a PatternFly `Switch` with the visible "Show only my gateways" label and a boolean on/off state, not as a pressed-state button. Verify enabling the switch returns only the user's gateways across all pages with correct totals, resets pagination, and combines with search and sort. Verify the switch state is encoded in the URL and restored on reload. Verify a user who can see only other people's gateways sees the switch and a clear empty state when it is enabled, and can turn it off. Verify unauthorized gateways never affect switch visibility or appear in results. Verify the switch renders on its own toolbar row below the search input, other filters, and the Provision gateway action, horizontally aligned with the filtering controls and with its track and label centered relative to each other using PatternFly layout rather than manual offsets. Verify no empty toolbar row appears when the switch is hidden, and that both toolbar rows stay usable at narrow viewport widths and at increased browser zoom without overlap or unintended extra wrapping.

#### Scenario: WEB-UIEX-07.01 -- Switch visible when another owner's gateway exists on a later page

- GIVEN the signed-in user's authorized gateway list spans several pages
- AND a gateway owned by another user appears only on a later page
- WHEN the user opens the gateway list
- THEN the console SHALL read the API existence flag for the full authorized list without enumerating every page
- AND the "Show only my gateways" switch SHALL be visible
- AND the control SHALL render as an on/off switch, not as a pressed-state button

#### Scenario: WEB-UIEX-07.02 -- Switch hidden when the user owns every visible gateway

- GIVEN every gateway the signed-in user is authorized to see is owned by that user
- WHEN the user opens the gateway list
- THEN the "Show only my gateways" switch SHALL NOT be shown

#### Scenario: WEB-UIEX-07.03 -- Enabling the switch returns only the user's gateways across pages

- GIVEN the switch is visible and currently off
- AND the user owns gateways that span more than one page of the authorized list
- WHEN the user turns the switch on
- THEN the console SHALL request the ownership filter from the API applied before pagination
- AND the list SHALL show only gateways the user owns, with the total and page count reflecting the filtered results
- AND the collection SHALL reset to its first page
- AND any active search and sort SHALL remain applied together with the ownership filter

#### Scenario: WEB-UIEX-07.04 -- User who owns no visible gateway sees a clear empty state

- GIVEN the user is authorized to see only gateways owned by other people
- WHEN the user turns the switch on
- THEN the list SHALL present a localized empty state explaining there are no gateways the user owns
- AND the switch SHALL remain visible so the user can turn the filter off and restore the full authorized list

#### Scenario: WEB-UIEX-07.05 -- Unauthorized gateways do not affect the switch or results

- GIVEN gateways exist that the signed-in user is not authorized to see
- WHEN the user opens the gateway list and turns the "Show only my gateways" switch on
- THEN those unauthorized gateways SHALL NOT influence whether the switch is shown
- AND they SHALL NOT appear in the filtered or unfiltered results

#### Scenario: WEB-UIEX-07.06 -- A soft-deleted owned gateway does not corrupt the switch

- GIVEN the signed-in user owns gateway X
- AND the user is also authorized to see at least one other gateway the user does not own
- WHEN gateway X is soft-deleted while the user's `gateway:owner` binding on X is still live
- THEN the user's owned set SHALL no longer include gateway X
- AND the owned set SHALL remain a subset of the user's accessible (non-deleted) gateways
- AND the "Show only my gateways" switch SHALL stay visible because the accessible set still contains a gateway the user does not own

#### Scenario: WEB-UIEX-07.07 -- Ownership switch sits on its own row below the filters

- GIVEN the "Show only my gateways" switch is visible
- WHEN the user views the gateway list toolbar
- THEN the search input, any other filters, and the Provision gateway action SHALL appear on the first toolbar row
- AND the switch SHALL appear on a second toolbar row directly below the first row
- AND the switch SHALL be horizontally aligned with the toolbar's filtering controls, with its track and label centered relative to each other using PatternFly layout and not manual offsets

#### Scenario: WEB-UIEX-07.08 -- Hidden switch leaves no empty row and narrow layouts stay usable

- GIVEN every gateway the signed-in user is authorized to see is owned by that user, so the switch is hidden
- WHEN the user views the gateway list toolbar at a narrow viewport width or at increased browser zoom
- THEN the toolbar SHALL NOT render an empty second row
- AND the first-row controls SHALL remain usable without content overlap and without unintended extra wrapping

### Requirement: WEB-UIEX-08 -- Bulk Gateway Deletion From the List

The gateway list SHALL let a user select several gateways and delete them together. Delete SHALL be the only bulk action. The bulk-delete action and the per-row delete action (WEB-UIEX-06) SHALL share the same per-gateway deletion workflow, API authorization, and confirmation discipline. The implementation-intent mockup and its design-review states are the `SelectionActive`, `BulkDeleteConfirm`, and `BulkDeletePartialFailure` stories in `specs/web-console/mockups/gateways/gateway-list.stories.tsx` (mockup `specs/web-console/mockups/gateways/gateway-list.tsx`), alongside the existing `Loaded` and `OwnershipFilterOn` states.

**Row selection.** Every gateway row SHALL present a selection checkbox whose accessible name identifies that gateway (for example "Select gateway kim-gateway"). The list SHALL present a header bulk-selection control, aligned with the selection column, that reflects three states correctly: unchecked when no eligible row is selected, checked when every eligible row on the current page is selected, and indeterminate when only some eligible rows are selected. The checkboxes and the bulk-selection control SHALL be PatternFly selection components, not custom controls.

**Selection scope.** Selection scope SHALL be the current page only. The header bulk-selection control SHALL select the eligible rows on the current page and SHALL NOT silently select gateways on other pages or fetch the entire collection. The current-page scope SHALL be labeled so the user understands what the bulk-selection control affects. The list SHALL clear the selection when the page, page size, search query, any filter (including the "Show only my gateways" filter, WEB-UIEX-07), or the sort changes, so a hidden row can never be deleted unexpectedly.

**Eligibility and authorization.** A row the user cannot delete SHALL keep a visible selection checkbox, but that checkbox SHALL be disabled with an accessible explanation of why selection is unavailable. Eligibility SHALL be derived from the gateway's authoritative `can_delete` capability (WEB-UIEX-03, WEB-UIEX-06), never inferred from ownership alone or from the "Show only my gateways" ownership filter. Selection SHALL NOT bypass server authorization: the API remains the authorization boundary and SHALL reject an unauthorized delete with `403` regardless of any client affordance (`security/rbac-enforcement.spec.md`, SEC-RBAC-10).

**Bulk-actions control.** The list SHALL present a PatternFly bulk-actions control aligned with the table's selection controls and the existing toolbar (`patterns/filter-toolbar.md`). The header bulk-selection control SHALL stay visible whenever the current page shows gateway rows, including before anything is selected. The bulk Delete action and the deselect-all action SHALL appear only while at least one gateway is selected; with no selection the toolbar SHALL show no bulk action, not even a disabled one. While a selection exists, the control SHALL show the count of selected gateways and SHALL offer a clear way to deselect all. Delete SHALL be its only action, rendered with the destructive styling supported by the chosen PatternFly component. While bulk deletion requests are in flight, Delete SHALL stay visible and disabled, so the selected count stays visible during the operation.

**Toolbar layout.** The bulk selection control at the leading edge, the search input, filters, the bulk-delete action when it is shown, the primary provisioning action, and pagination SHALL share one intentionally aligned primary toolbar row. The "Show only my gateways" ownership switch SHALL remain on its own separate row below that row, per WEB-UIEX-07.

**Confirmation.** Before any deletion, the list SHALL open a confirmation dialog that states how many gateways will be deleted, identifies the selected gateways, and explains the existing deletion consequences (`platform/gateway-deletion-finalization.spec.md`). The dialog SHALL provide explicit Delete and Cancel actions. Cancel SHALL leave every gateway unchanged and perform no deletion.

**Execution and concurrency.** On confirmation, the console SHALL delete each selected gateway through the existing per-gateway deletion workflow and API authorization used by WEB-UIEX-06 (`DELETE /api/hypershell/v1/gateways/{id}`). The console SHALL prevent duplicate submissions while deletion requests are in flight. When deletion issues one request per gateway, the console SHALL bound request concurrency and SHALL NOT send an unbounded burst (`standards/ui/trust-performance.spec.md`).

**Results and partial failure.** The console SHALL report success and failure per gateway. On partial failure it SHALL show which deletions were accepted and which failed, SHALL retain the failed selections where appropriate, and SHALL allow retry of the failures without resubmitting the already-accepted deletions. The console SHALL distinguish an accepted asynchronous deletion (the API accepted the request and teardown proceeds asynchronously per `platform/gateway-deletion-finalization.spec.md`) from completed resource cleanup, and SHALL NOT present the former as the latter.

**Refresh and reconciliation.** After the requests complete, the console SHALL refetch the authoritative gateway list and totals (WEB-API-01, invalidating the collection query per WEB-DATA-01), SHALL keep pagination valid, and SHALL reconcile the selection against the refreshed rows. The console SHALL NOT present a failed deletion as success and SHALL NOT remove a gateway's row solely because a delete request was attempted.

**Accessibility.** The selection checkboxes, the header bulk-selection control, the bulk-actions control, and the confirmation dialog SHALL support keyboard and screen-reader operation, visible focus, responsive layouts, and browser zoom per `standards/ui/accessibility.spec.md`.

**Verification:** Exercise a page containing deletable and view-only gateways. Verify every row has a selection checkbox with a gateway-specific accessible name, the view-only row's checkbox is disabled with an accessible explanation, and the header bulk-selection control shows unchecked, checked, and indeterminate states. Verify the header control selects only eligible rows on the current page, the scope is labeled, and selection clears on page, page-size, search, filter, and sort changes. Verify that with no selection the header bulk-selection control is visible and no bulk action is shown, and that after a selection the bulk-actions control shows the selected count, offers deselect-all, and shows an enabled Delete. Verify confirmation states the count and names the gateways, Cancel performs no deletion, and Delete reuses the per-gateway deletion workflow. Verify all-success, all-failure, and partial-failure results report per-gateway outcomes, retain and retry failures without resubmitting successes, and distinguish an accepted asynchronous deletion from completed teardown. Verify the list and totals refetch, pagination stays valid, the selection reconciles against refreshed rows, a failed deletion is never shown as success, and a server `403` is returned for an unauthorized delete regardless of the affordance. Run the repository UI build gate against the updated mockup and verify keyboard, screen-reader, focus, responsive, and zoom behavior.

#### Scenario: WEB-UIEX-08.01 -- Selecting eligible rows shows the count and the Delete action

- GIVEN the gateway list page shows gateways the user can delete
- WHEN the user selects one or more eligible rows
- THEN the bulk-actions control SHALL show the number of selected gateways
- AND the Delete bulk action SHALL appear, enabled
- AND the user SHALL have a clear way to deselect all

#### Scenario: WEB-UIEX-08.02 -- Header control reflects the indeterminate state

- GIVEN the current page has several eligible gateways
- WHEN the user selects some but not all of the eligible rows
- THEN the header bulk-selection control SHALL show the indeterminate state
- WHEN the user selects every eligible row on the page
- THEN the header bulk-selection control SHALL show the checked state

#### Scenario: WEB-UIEX-08.03 -- Current-page scope and selection clearing

- GIVEN the user has selected eligible gateways on the current page
- WHEN the user changes the page, page size, search query, a filter, or the sort
- THEN the selection SHALL be cleared
- AND the header bulk-selection control SHALL act only on eligible rows of the current page, never selecting gateways on other pages or fetching the entire collection

#### Scenario: WEB-UIEX-08.04 -- Ineligible row is disabled and the server enforces authorization

- GIVEN the user can view gateway gw-view but its `can_delete` capability is false
- WHEN the user views the gateway list
- THEN gw-view SHALL show a disabled selection checkbox with an accessible explanation
- AND gw-view SHALL NOT be included when the header control selects the current page
- AND a delete request for gw-view SHALL be rejected by the API with `403` regardless of any client affordance

#### Scenario: WEB-UIEX-08.05 -- Confirmation identifies scope and Cancel performs no deletion

- GIVEN the user has selected two eligible gateways and triggers the bulk Delete action
- WHEN the confirmation dialog opens
- THEN it SHALL state that two gateways will be deleted and identify them
- AND it SHALL explain the existing deletion consequences
- WHEN the user chooses Cancel
- THEN no gateway SHALL be deleted and the gateways SHALL remain unchanged

#### Scenario: WEB-UIEX-08.06 -- All-success bulk delete refreshes the list and totals

- GIVEN the user confirms deletion of two eligible gateways
- AND the API accepts both deletions
- WHEN the requests complete
- THEN each deletion SHALL reuse the per-gateway deletion workflow (`DELETE /api/hypershell/v1/gateways/{id}`)
- AND the console SHALL refetch the authoritative list and totals and keep pagination valid
- AND the console SHALL reconcile the selection against the refreshed rows

#### Scenario: WEB-UIEX-08.07 -- Partial failure retains failures and allows retry

- GIVEN the user confirms deletion of gateways gw-a and gw-b
- WHEN gw-a is accepted and gw-b fails
- THEN the console SHALL report the per-gateway outcomes for gw-a and gw-b
- AND gw-b SHALL remain selected so the user can retry it
- AND retrying SHALL resubmit only gw-b and SHALL NOT resubmit gw-a
- AND gw-b's row SHALL NOT be removed or shown as deleted solely because a request was attempted

#### Scenario: WEB-UIEX-08.08 -- Bounded concurrency and no duplicate submissions

- GIVEN the user confirms deletion of many eligible gateways with one request per gateway
- WHEN the console issues the deletion requests
- THEN it SHALL bound request concurrency rather than sending an unbounded burst
- AND it SHALL prevent duplicate submissions while the requests are in flight

#### Scenario: WEB-UIEX-08.09 -- Accepted asynchronous deletion is distinguished from completed cleanup

- GIVEN the API accepts a gateway deletion and teardown proceeds asynchronously (`platform/gateway-deletion-finalization.spec.md`)
- WHEN the console reports the result
- THEN it SHALL present the deletion as accepted with teardown in progress
- AND it SHALL NOT present the accepted deletion as completed resource cleanup

#### Scenario: WEB-UIEX-08.10 -- No selection shows the selection control and no bulk action

- GIVEN the gateway list page shows gateways and no gateway is selected
- WHEN the toolbar renders
- THEN the header bulk-selection control SHALL be visible
- AND the toolbar SHALL show no Delete bulk action and no deselect-all action, enabled or disabled
- WHEN the user selects one eligible gateway and then deselects it
- THEN the Delete bulk action and the deselect-all action SHALL disappear again

### Requirement: WEB-UIEX-04 -- Gateway Placement Selection

The gateway provisioning form SHALL collect a gateway name and a placement intent rather than a cluster selection. The placement intent is a capability-label selector. The form's placement choices, how they map to selectors, and placement availability are defined in [`gateway-provision-placement.spec.md`](./gateway-provision-placement.spec.md), starting with WEB-PLC-01 Placement Intent Contract. The form SHALL NOT present a cluster selector and SHALL NOT submit a user-selected `cluster_id`; the backend resolves and assigns the concrete cluster identifier, or late-binds the gateway (created `Pending` with an empty `cluster_id`) when no cluster matches the selector yet, per [`gateway-provision-placement.spec.md`](./gateway-provision-placement.spec.md) WEB-PLC-07. The form SHALL NOT collect a Kubernetes namespace; the host adapter SHALL omit namespace because the API server assigns it.

The gateway collection and gateway details SHALL display the resolved managed-cluster name for every gateway whose backend-assigned `cluster_id` is present. Gateway details SHALL resolve one stable cluster identifier through the managed-cluster API and provide a direct retry action when name resolution fails. The gateway collection SHALL normalize and deduplicate the visible page's non-empty cluster identifiers through one application-owned normalizer, use that same normalized sequence for the batch cache key and API request, resolve it through one bounded managed-cluster list request, and cache that batch for 60 seconds. Both experiences SHALL render explicit loading and unavailable states without exposing the raw identifier as a display fallback.

**Verification:** Inspect the composed provisioning form, its placement-intent request payload, the SDK adapter, and the managed-cluster name resolution on the gateway collection and gateway details. Confirm the form presents no cluster selector, omits namespace, and submits a placement intent rather than a user-selected `cluster_id`, consistent with `gateway-provision-placement.spec.md` WEB-PLC-01, and that the created Gateway response contains the server-assigned namespace and backend-resolved cluster. Cold-render the gateway collection with distinct managed-cluster identifiers and confirm placement resolution issues one managed-cluster list request and no per-cluster get requests; repeat with duplicate identifiers and confirm they are deduplicated. A missing cluster or failed placement batch SHALL preserve the gateway rows and render their placement values as unavailable.

#### Scenario: WEB-UIEX-04.01 -- Provisioning Submits Placement Intent

- GIVEN the provisioning form has loaded
- WHEN the user makes the placement choices and provisions a gateway
- THEN the request SHALL contain the placement intent defined by `gateway-provision-placement.spec.md` WEB-PLC-01
- AND the request SHALL NOT contain a user-selected `cluster_id`
- AND the request SHALL omit namespace
- AND the created Gateway response SHALL contain the server-assigned namespace

#### Scenario: WEB-UIEX-04.02 -- Gateway Collection Shows Placement Names

- GIVEN a gateway has a backend-assigned `cluster_id` for an existing managed cluster
- WHEN the gateway collection renders that row
- THEN the Cluster column SHALL show the managed cluster's name
- AND it SHALL NOT show the managed cluster identifier

#### Scenario: WEB-UIEX-04.03 -- Gateway Details Show Placement Names

- GIVEN a gateway has a backend-assigned `cluster_id` for an existing managed cluster
- WHEN the gateway details render
- THEN the Cluster value SHALL show the managed cluster's name
- AND it SHALL NOT show the managed cluster identifier

### Requirement: WEB-UIEX-05 -- Gateway Detail Connection and Service Accounts

The gateway detail page SHALL present a connection-forward experience. The page header SHALL retain the gateway name, inline status, the Open gateway console action, and the rename/delete Actions dropdown defined in `WEB-UIEX-03`.

Below the header, the page SHALL use PatternFly Tabs with these primary tabs in order:

1. `Connection`
2. `Service accounts`
3. `Details`

The selected tab SHALL use the validated `tab` search parameter per `WEB-DATA-02`. Its values SHALL be `connection`, `service-accounts`, and `details`. A shared URL and browser refresh SHALL reopen the selected tab. Browser Back and Forward SHALL restore the previous selection. A missing or invalid value SHALL select `Connection`.

The `Details` tab SHALL contain the existing gateway description list (status, cluster, endpoint, CLI connection command, and namespace), using the same values, loading, unavailable, and placement-resolution behavior required elsewhere in this specification.

The `Connection` tab SHALL guide the user through two ordered steps using an accessible ordered structure with a visible label and description for each step:

1. **One-time setup.** The step SHALL present, as a single read-only PatternFly Clipboard Copy value, one combined script of numbered commands run in order: the `openshell gateway add` login command produced from the authorized gateway response, using the same command construction, shell-argument encoding, and missing-value handling required by `WEB-UIEX-03`; a command that downloads the profile file for the provider type used by the provider-create command, followed by the `openshell provider profile import -f <profile>.yaml` command that imports it (a documentation link alone is not sufficient: the combined script SHALL be runnable verbatim without separately locating the file); one `openshell provider create` command for the `google-vertex-ai` provider that reads credentials and configuration from the user's own environment rather than requiring hand-edited secrets; and the command that routes a Claude model through the provider. When required connection values are absent, the step SHALL explain that login is unavailable rather than present an incomplete script. An expandable details disclosure SHALL state that the provider profile's import scope (`--global` or workspace) MUST match the scope used by the provider-create command (or its `--global-profile` flag): a scope mismatch reproduces the "profile not found" error even when the profile has already been imported. An expandable details disclosure SHALL document the Application Default Credentials prerequisite, the environment variables the provider-create command reads, the command that routes a Claude model through the provider, and the sandbox routing caveats, including reaching Vertex through `inference.local` and not setting `CLAUDE_CODE_USE_VERTEX` inside the sandbox. The step SHALL NOT display, request, or persist Google Cloud credentials, service-account keys, project identifiers, or access tokens in the browser.

2. **Create a sandbox.** The step SHALL present an `openshell sandbox create` command that names a sandbox, attaches the provider from the one-time setup step, and launches the agent, as a read-only Clipboard Copy value. The command SHALL NOT set CPU or memory resource values, so the gateway applies the platform's fleet default sandbox resources (`platform/platform-gateway-policy.spec.md` PLAT-PGP-08). Those defaults are checked against every enforced platform policy (PLAT-PGP-04), while a hardcoded value could be refused by one.

The `Service accounts` tab SHALL own the gateway-scoped automation identity workflow. It SHALL include the heading, create action, responsive collection, one-time credential handoff, command groups, and lifecycle actions defined in [`openshell-gateway-service-accounts.spec.md`](../platform/openshell-gateway-service-accounts.spec.md).

The tab SHALL use the canonical shared resource-table components. It SHALL consume service-account operations through the gateway management UI package's application port and the host API adapter.

The UI SHALL obtain the create action, allowed roles, and account-scope explanation from the server-provided service-account capabilities. It SHALL not infer them from browser session roles or visible rows.

The one-time view SHALL keep the client secret in local component state only. It SHALL not place the secret in a TanStack Query query or mutation cache, navigation state, application context, or a domain probe.

Every Clipboard Copy control SHALL have a localized accessible name and visible success feedback, and each command SHALL remain usable at narrow viewport widths without causing page-level horizontal overflow. Step commands other than the login command describe the OpenShell CLI workflow and SHALL NOT be presented as authorized live values from the HyperShell API; user- or environment-specific values the console cannot supply SHALL be shown as clearly editable placeholders or read from the user's own environment by the CLI. The one-time setup and sandbox steps SHALL NOT issue HyperShell API requests.

**Verification:** Open a gateway detail page and confirm `Connection` is selected by default. Confirm that `Service accounts` is the second tab and `Details` renders the former description list unchanged. Confirm that the `Connection` tab does not contain a service-account management link. Switch tabs and confirm the URL, refresh, and browser Back and Forward restore selection. Confirm a missing or invalid value selects `Connection`. Copy each interactive command and verify visible feedback and accessible names. Feed a gateway with missing connection values and confirm that the login step reports the problem without a partial command. Confirm that, within the one-time setup script, the profile-import command appears before the provider-create command and that the expandable details state the `--global`/workspace scope-matching requirement against the provider-create command. Confirm that the provider details retain the ADC prerequisite, environment variables, inference-routing command, and `inference.local` and `CLAUDE_CODE_USE_VERTEX` caveats. Confirm that the one-time setup and sandbox steps issue no HyperShell API requests and expose no Google Cloud credentials. Exercise the service-account collection, create form, one-time view, setup commands, revoke, delete, loading, empty, no-match, error, and uncertain-create states. Register both an interactive and a service-account connection to one gateway and confirm that their local aliases do not collide. Confirm the client secret never enters query data, navigation state, context, probes, logs, or URLs. Exercise keyboard, screen-reader, zoom, localization, RTL, and narrow-viewport behavior for the complete journey.

#### Scenario: WEB-UIEX-05.01 -- Connection Tab Is the Default

- GIVEN an authenticated user opens a gateway detail page
- WHEN the page renders
- THEN the `Connection` tab SHALL be selected
- AND the two ordered connection steps SHALL be visible
- AND the `Service accounts` tab SHALL be available
- AND the operational description list SHALL be available under the `Details` tab

#### Scenario: WEB-UIEX-05.02 -- Login Command Uses Authorized Values

- GIVEN a gateway whose response includes endpoint and OIDC connection values
- WHEN the `Connection` tab renders the login step
- THEN the `openshell gateway add` command SHALL contain those values encoded as safe shell arguments
- AND copying it SHALL produce visible success feedback

#### Scenario: WEB-UIEX-05.03 -- Provider Step Reads the Environment

- GIVEN the user has configured Application Default Credentials
- WHEN the user copies the provider step command
- THEN the command SHALL create the `google-vertex-ai` provider from the user's environment
- AND the browser SHALL NOT display or transmit Google Cloud credentials
- AND the expandable details SHALL document the ADC prerequisite, required environment variables, model routing, and sandbox routing caveats

#### Scenario: WEB-UIEX-05.04 -- Missing Connection Values

- GIVEN a gateway whose endpoint or OIDC values are absent
- WHEN the `Connection` tab renders the login step
- THEN the step SHALL explain that gateway login is unavailable
- AND it SHALL NOT present an incomplete `openshell gateway add` command

#### Scenario: WEB-UIEX-05.05 -- Profile Import Command Precedes Provider Create Command

- GIVEN the `Connection` tab renders the one-time setup step
- WHEN the user reads the combined script in its single Clipboard Copy value
- THEN the `openshell provider profile import -f <profile>.yaml` command for the provider type used by the provider-create command SHALL appear before the `openshell provider create` command
- AND an expandable details disclosure SHALL state that the import scope MUST match the scope used by the provider-create command

#### Scenario: WEB-UIEX-05.06 -- Profile Download Command Precedes Profile Import Command

- GIVEN the `Connection` tab renders the one-time setup step
- WHEN the user reads the combined script in its single Clipboard Copy value
- THEN a command that downloads the provider profile file SHALL appear before the `openshell provider profile import` command

#### Scenario: WEB-UIEX-05.07 -- Provider Credential Reaches a Containerized CLI

On macOS, `scripts/install-openshell.sh` installs downstream OpenShell builds as a wrapper that runs the CLI in a podman or docker container. The wrapper forwards a fixed set of variables into the container, plus each variable named in `OPENSHELL_FORWARD_ENV` (names separated by spaces or commas). It forwards every variable by name only, so the value never appears in process arguments. The native CLI on Linux ignores `OPENSHELL_FORWARD_ENV`.

- GIVEN the `Connection` tab renders the provider-create command for a provider that reads its credential from the user's environment with `--from-existing`
- WHEN the user copies the command
- THEN the command SHALL set `OPENSHELL_FORWARD_ENV` to the name of each credential variable the provider reads (for EnMaaS, `ANTHROPIC_API_KEY`) on the same `openshell provider create` invocation
- AND the command SHALL NOT place the credential value in `OPENSHELL_FORWARD_ENV` or in any command argument
- AND the same command SHALL work unchanged with the native CLI and with the macOS wrapper

### Requirement: WEB-UIEX-09 -- Typeahead Pickers in Dialogs

A dialog typeahead picker is a form field inside a PatternFly `Modal` where the user types text, the console searches a server-backed list, and the user picks one option. These pickers are the Person picker and the platform service account finder of the Grant access dialog (`gateway-access-management.spec.md` WEB-ACC-04, WEB-ACC-12) and the Person field of the Add owner dialog (`platform-service-accounts.spec.md` WEB-PSA-19). Each picker SHALL meet this requirement, and so SHALL every typeahead picker that is added to a dialog later.

**Component.** Each picker SHALL use the PatternFly 6 `Select` typeahead: a `MenuToggle` with the `typeahead` variant and a text input, and a `Select` with `SelectList` and `SelectOption` children. The keyboard and focus behavior below SHALL follow the PatternFly typeahead example, which implements the WAI-ARIA combobox pattern. The pickers SHALL get this behavior from one shared hook or component that `packages/gateway-management-ui` exports (WEB-PKG-04). The web console host SHALL import it and SHALL NOT keep a copy.

**Menu placement.** While the modal is open, the options menu SHALL render next to the dialog element, inside the modal's focus trap (the parent element of the element with the `dialog` role). The pickers SHALL do this with `modalMenuAppendTo`, which the gateway management UI package exports, given the id of the picker's input. The result SHALL be:

- the options stay exposed to assistive technologies the whole time the menu is open, including after the dialog renders again because the user typed, results arrived, or other dialog state changed;
- the menu is not cut off by the modal's scrolling content; and
- focus can move into the menu.

**Semantics.** The text input SHALL have the `combobox` role, `aria-autocomplete="list"`, `aria-expanded` that matches the menu state, and `aria-controls` that names the options list. The options list SHALL have the `listbox` role and each option the `option` role. The input SHALL keep its visible label as its accessible name and SHALL keep the helper text that its owning requirement associates with it. While an option is focused, the input's `aria-activedescendant` SHALL name that option. While no option is focused, the input SHALL have no `aria-activedescendant`. DOM focus SHALL stay in the input while the user moves through the options, so the user can continue to type.

**Keyboard.** With focus in the input:

| Key | Menu closed | Menu open |
| --- | --- | --- |
| ArrowDown | Opens the menu | Moves focus to the next focusable option, from the last to the first |
| ArrowUp | Opens the menu | Moves focus to the previous focusable option, from the first to the last |
| Enter | Opens the menu | Selects the focused option when it is selectable, closes the menu, and shows the selected option's label in the input. With no focused option, or with an unavailable option focused, it selects nothing and the menu stays open |
| Escape | The modal closes, as for any other control in the modal | Closes the menu, keeps the entered text, keeps focus in the input, and keeps the modal open |
| Tab | Moves focus to the next control | Closes the menu without a selection change and moves focus to the next control |

Enter in the input SHALL NOT submit the dialog. A selection made with Enter SHALL have the same effect as a selection made with the pointer, for example the client ID lookup of WEB-ACC-12. A selection SHALL keep focus in the input.

The Enter and Tab behavior follows the PatternFly 6 `Select` typeahead example (`SelectTypeahead.tsx` in `@patternfly/react-core` 6.6.1) and the WAI-ARIA Authoring Practices combobox pattern: Enter in the input acts only on the picker, and Tab leaves the picker without a selection change.

**Focused option.** The focused option SHALL have the PatternFly focused treatment, which does not rely on color alone, and SHALL scroll into view inside the menu. A screen reader SHALL announce its label and its description (a username, a client ID, or an unavailable reason) when it gets focus. When the options change, for example when new results arrive, no option SHALL be focused until the user presses ArrowUp or ArrowDown again.

**Option types.** A picker shows three types of option:

| Type | Examples | Keyboard focus | Enter |
| --- | --- | --- | --- |
| Selectable option | A person; a `ready` or `degraded` platform service account | Reachable | Selects it |
| Unavailable option | A platform service account that cannot get a grant, with its reason as the description (WEB-ACC-12) | Reachable, and announced as disabled (`aria-disabled`) with its reason | Selects nothing |
| Status option | Loading, no results, more results match | Skipped | Not applicable |

Status options and unavailable options SHALL use `aria-disabled`, so they stay visible and readable. This follows the focusable disabled item of WEB-PSA-08, so the user can find out why an option is not available. When no option can get focus, ArrowUp and ArrowDown SHALL leave no option focused.

**Search.** Each picker SHALL keep the search behavior of its owning requirement: the 250 millisecond debounce, cancellation of superseded requests, literal search text, a bounded number of requests (`standards/ui/trust-performance.spec.md`), and its loading, no results, more results, and error with retry states.

**Verification:** Each picker SHALL have component tests that type into the picker, wait for the options, and use the keyboard to:

- move focus with ArrowDown and ArrowUp, including the wrap at each end, and check `aria-activedescendant`;
- select an option with Enter;
- skip status options and reach an unavailable option without selecting it;
- close the menu with Escape and keep the modal open, and close the modal with a second Escape;
- close the menu with Tab without a selection change, and move focus to the next control in the modal; and
- press Enter with no option focused, with no dialog submission.

The tests SHALL also check that the options have no ancestor with `aria-hidden="true"` after the dialog renders again while the menu is open. Each test SHALL fail without the behavior it checks. The Grant access and Add owner dialogs SHALL pass the checks of `standards/ui/accessibility.spec.md` for a typeahead in a modal, including keyboard-only completion (UIS-A11Y-03) and screen-reader announcement of the focused option (UIS-A11Y-02).

#### Scenario: WEB-UIEX-09.01 -- Options stay exposed after the dialog renders again

- GIVEN the Grant access dialog is open with **Platform service account** selected
- WHEN the user types `rel` in the finder, the finder lists `release-pipeline`, and the dialog renders again
- THEN `release-pipeline` SHALL be exposed to assistive technologies as an option
- AND no ancestor of the option SHALL have `aria-hidden="true"`
- AND the menu SHALL NOT be cut off by the modal's scrolling content

#### Scenario: WEB-UIEX-09.02 -- Choose an option with the keyboard

- GIVEN the Add owner dialog is open and the Person field lists `Dana Diaz` and `Dan Ortiz`
- WHEN the user presses ArrowDown
- THEN `Dana Diaz` SHALL be the focused option, and the input's `aria-activedescendant` SHALL name it
- AND a screen reader SHALL announce `Dana Diaz` with the username
- WHEN the user presses ArrowDown and then Enter
- THEN `Dan Ortiz` SHALL be selected, the menu SHALL close, and the input SHALL show `Dan Ortiz`
- AND focus SHALL stay in the input and the dialog SHALL stay open

#### Scenario: WEB-UIEX-09.03 -- The first Escape closes only the menu

- GIVEN the Grant access dialog is open and the Person picker menu is open
- WHEN the user presses Escape
- THEN the menu SHALL close, the entered text SHALL stay, and focus SHALL stay in the input
- AND the dialog SHALL stay open
- WHEN the user presses Escape again
- THEN the dialog SHALL close

#### Scenario: WEB-UIEX-09.04 -- Status options are skipped and unavailable options are announced

- GIVEN the finder lists `release-pipeline` (ready), `payments-ci` (disabled), and `docs-preview-bot` (provisioning), followed by a status option that says more accounts match
- WHEN the user presses ArrowDown twice
- THEN `payments-ci` SHALL be focused and announced as disabled with its unavailable reason
- WHEN the user presses Enter
- THEN no account SHALL be selected and the menu SHALL stay open
- WHEN the user presses ArrowDown twice
- THEN focus SHALL move to `docs-preview-bot` and then back to `release-pipeline`, and SHALL skip the status option

#### Scenario: WEB-UIEX-09.05 -- No option can get focus while results load

- GIVEN the user typed in the Person field of Add owner and the only option is the loading status option
- WHEN the user presses ArrowDown
- THEN no option SHALL be focused and the input SHALL have no `aria-activedescendant`
- AND when the user presses Enter, the dialog SHALL NOT be submitted

#### Scenario: WEB-UIEX-09.06 -- Tab closes the menu and moves on

- GIVEN the Grant access dialog is open with **Person** selected, the user typed `da`, and the Person picker menu lists `Dana Scully`
- WHEN the user presses Tab
- THEN the menu SHALL close and no person SHALL be selected
- AND the input SHALL keep the entered text `da`
- AND focus SHALL move to the next control in the dialog, not into the menu
- AND the dialog SHALL stay open

### Requirement: WEB-UIEX-10 -- Repository Source Links

Wherever the console tells the user to change something in a repository, it SHALL point
at the file: an imported resource's declaration (PLAT-DATA-11) or the registration file
(PLAT-DATA-39). Each feature specification names its places: the repository-managed
platform service account (WEB-PSA-25), the repository-managed CI trust (WEB-CIT-06), and
the registration guidance and delete confirmation of a registration (WEB-REPO-06,
WEB-REPO-15). Those places SHALL use the rules of this requirement.

**One link function.** One application function with no React dependency SHALL build
every forge link of these places: the source links of PLAT-DATA-11 ("Source links") and
the view, edit, and new-file links of the registration file (PLAT-DATA-45). It SHALL be
part of the application layer of `packages/gateway-management-ui` and exported through
the package's public exports (WEB-PKG-04), so that the CI trusts tab and the host
features use the same function. The registration guidance function of WEB-REPO-06 SHALL
take its links from it. It SHALL take only the `Repository` fields that the rules name
(`provider`, `url`, `forge_full_name`, `forge_default_branch`, `import_source`,
`import_path`, `verified_commit_sha`) and the `source_path` and `source_commit_sha` of the
resource, and SHALL return typed links: view the file, edit the file, or view the import
root, each with its URL, or none. It SHALL write each path segment and ref with `Encode`
and `Path` of PLAT-DATA-45, and SHALL apply the "Import root" and "Segments" rules of
PLAT-DATA-11 ("Source links"). It SHALL parse each result and return none for a URL that is
not `https`, has user information, or has a host other than `github.com` for `provider`
`github` or the host of `url` for `provider` `forgejo`. The GitHub base SHALL come from
the external link registry (`gitHub`), so that browser source has no other forge URL
literal (`pnpm run external-links:static`).

**Repository read.** For an imported resource, the console SHALL get the `Repository`
fields through an application port operation, `getRepositoryLinkContext`, that the host
adapter implements with `GET /api/hypershell/ext/repositories/{id}` and maps to only the
fields above. The query key SHALL be the `Repository` ID. The query SHALL have a
5-minute stale time, SHALL be retried at most once, SHALL NOT be retried after `403` or
`404`, and SHALL be cancelled when no place that needs it is rendered. It SHALL run only
while a place that shows the links is rendered; a table SHALL NOT read the `Repository`
of each row on load (UIS-PERF-02). On the registration pages the console SHALL use the
registration detail query it already holds (WEB-REPO-08) and SHALL send no second
request.

**States.** The message of each place keeps its text in every state. The links add to
the message; they never replace it.

| Condition | Presentation |
| --- | --- |
| The `Repository` read is loading | The message without a path or links. No spinner and no placeholder. |
| The read returns `403` or `404` | The message without a path or links, and no field of the `Repository`, because the user cannot read the registration (PLAT-DATA-41). Source: `patterns/permission-gate.md` (no content beyond the user's access). |
| The read fails for another reason | The message without a path or links, and no error alert, because the message is still correct and complete. The failure is published as a dependency fact (below). |
| The function returns the file links | The repository-relative path of the file as selectable literal text, then a link that views the file at the imported commit and a link that edits it on the default branch, when the function returns each. |
| The function returns only the import root link | Text that says that no file of the repository declares the resource (for example a remote base or a generator), then a link that views the import root at the imported commit. |
| The function returns no link | The message without a path or links. |

**Presentation.** The path SHALL be React text in a code element, never a link. Each
link SHALL use the external-link treatment of WEB-PSA-10: the PatternFly inline link
button rendered as an anchor, a new browser tab with `noopener` and `noreferrer`, the
external-link icon (`foundations/icon-status-tokens.md`, `ExternalLinkAltIcon`), and an
accessible name that names the action, the repository-relative path of the file (or
the import root), and that the link opens in a new tab, so that the links of two files
with the same file name in different directories have different names. The view link SHALL come before the edit link, in the reading
order and the focus order. One shared presentation component that
`packages/gateway-management-ui` exports SHALL render the path and the links of an
imported resource in every place (WEB-PSA-25, WEB-CIT-06, WEB-REPO-15). It SHALL take
the typed links and the path as props and SHALL fetch nothing. The registration
guidance keeps the button layout of WEB-REPO-06 and takes its links from the link
function. At
narrow widths the path SHALL wrap at any character and the links SHALL wrap below it
(`foundations/responsive-behavior.md`).

**Security and probes.** The console SHALL build a link only through the link function,
and SHALL take no URL, host, or path from a manifest value, a status message, or any
field other than those the function takes. It SHALL NOT use raw HTML injection (`make
check-forbidden-dom-injection`). Each `Repository` read SHALL run through the shared
use-case executor and publish its dependency facts through the fan-out probe port
(`standards/ui/domain-observability.spec.md`). No probe, log, URL, or query key SHALL
contain a source path, a link, or a `Repository` field other than its ID.

**Localization.** All new text SHALL be React Intl message descriptors in the
web-console locale catalog. Paths, repository names, and refs are data and SHALL be
passed to messages as values.

#### Scenario: WEB-UIEX-10.01 -- A message links to the declaring file

- GIVEN the imported resource X of the `Repository` R1, with `source_path` `.hypershell/base/platform/fullsend-hosted-psa.yaml` and `source_commit_sha` C1
- AND R1 has `provider` `github`, `forge_full_name` `openshift-online/hypershell`, and `forge_default_branch` `main`, and the user can read R1
- WHEN a place of this requirement shows its message for X
- THEN the message SHALL show `.hypershell/base/platform/fullsend-hosted-psa.yaml` as text
- AND a view link SHALL open `https://github.com/openshift-online/hypershell/blob/<C1>/.hypershell/base/platform/fullsend-hosted-psa.yaml` in a new tab with `rel` `noopener noreferrer`
- AND an edit link SHALL open `https://github.com/openshift-online/hypershell/edit/main/.hypershell/base/platform/fullsend-hosted-psa.yaml` in a new tab with `rel` `noopener noreferrer`
- AND each link SHALL have an accessible name that names its action, `fullsend-hosted-psa.yaml`, and the new tab

#### Scenario: WEB-UIEX-10.02 -- No file falls back to the import root

- GIVEN the imported resource Y of R1 with an empty `source_path` and `source_commit_sha` C1, and R1 has `import_source` `verified_commit`
- WHEN a place of this requirement shows its message for Y
- THEN the message SHALL say that no file of the repository declares the resource
- AND the only link SHALL open `https://github.com/openshift-online/hypershell/tree/<C1>/.hypershell` in a new tab

#### Scenario: WEB-UIEX-10.03 -- A user who cannot read the Repository gets the text only

- GIVEN the imported resource X of WEB-UIEX-10.01, and the read of R1 returns `404` for the user
- WHEN a place of this requirement shows its message for X
- THEN the message SHALL keep its text
- AND the page SHALL show no source path, no link to a file of R1, and no field of R1
- AND the console SHALL NOT retry the read

#### Scenario: WEB-UIEX-10.04 -- The function builds no unsafe link

- GIVEN a `Repository` with `provider` `github` and `url` `https://example.com/acme/app`, and another with an unknown `provider`
- WHEN the link function runs for a resource of each of them
- THEN it SHALL return no link
- AND for R1 and a `source_path` `.hypershell/my file#1.yaml`, the view link SHALL end with `/.hypershell/my%20file%231.yaml`

#### Scenario: WEB-UIEX-10.05 -- A table reads no Repository on load

- GIVEN a gateway whose first page of CI trusts has 20 repository-managed trusts of R1
- WHEN the CI trusts tab cold-loads
- THEN the console SHALL send no `Repository` request
- AND when the user expands three of those rows, the console SHALL send one `Repository` request for R1

### Requirement: WEB-I18N-01 -- Localization from First Implementation

React Intl / FormatJS SHALL own user-facing application messages from the first implementation. Messages SHALL use complete ICU expressions; concatenated translatable fragments and ad hoc pluralization are prohibited. CI SHALL extract and validate message catalogs and reject missing or malformed messages for supported release locales.

Dates, times, time zones, numbers, units, and plural rules SHALL use `Intl` through the localization layer. Moment.js, Day.js, or another general date library SHALL NOT be added without a requirement that native `Intl` and platform date primitives cannot meet.

Pseudo-localization and an RTL locale SHALL be part of regular verification even before a second production locale ships.

**Dates and times.** The web console, `packages/gateway-management-ui`, and `packages/operational-dashboard-ui` SHALL show dates and times in one format (`patterns/foundations/content-and-data.md`):

- A date-only value SHALL use the localized medium date (`dateStyle: "medium"`, or the equivalent `day: "numeric"`, `month: "short"`, `year: "numeric"`), for example `Oct 5, 2026` in English.
- A value with a time of day SHALL use the localized medium date with localized time to the minute and SHALL show the time zone, for example `Oct 5, 2026, 9:35 PM UTC`.
- A value with a time of day SHALL add seconds to that format only when its owning spec records that users must tell apart values within the same minute, and gives the reason. The value still shows the time zone, for example `Oct 5, 2026, 9:35:25 PM UTC`. The gateway **Created** value (WEB-GLIS-02) uses this format.
- A missing, invalid, or unparsable date SHALL show the localized **Unknown** value, never the raw API string or an empty cell.
- `packages/gateway-management-ui` SHALL export one shared date formatter, one shared date-and-time formatter, and one shared date-and-time formatter with seconds that apply these rules. The formatter with seconds SHALL use the same options as the date-and-time formatter plus `second: "2-digit"`. The web console and both packages SHALL use these formatters and SHALL NOT keep their own date format options.

**Missing values.** A visible value that has nothing to show SHALL use the value that says why (`patterns/foundations/content-and-data.md`): **Unknown** when the value could exist but is missing, unread, invalid, or not recognized; **Not applicable** when the resource or its state cannot have the value; **None** for an empty collection; `0` only when zero is the real number; and the `metric-unavailable` treatment for a whole unavailable metric, widget, or source. **Not available** SHALL appear only where the owning spec records that a field is hidden by authorization. A bare hyphen SHALL NOT stand for a value; hyphens remain only as literal content such as identifiers, commands, and ranges. An owning spec MAY name another value with a recorded meaning, for example **Not set** for an optional setting nobody entered (WEB-PSA-04).

**Verification:** Extract messages, build with pseudo-localized and RTL catalogs, and test expansion, mixed direction, time-zone transitions, plural categories, and missing translations on critical routes.

#### Scenario: WEB-I18N-01.01 -- Timestamps show their time zone

- GIVEN a policy audit finding whose `occurred_at` is `2026-10-05T21:35:00Z` and a browser in the `UTC` time zone with the `en` locale
- WHEN the finding row renders
- THEN its time SHALL read `Oct 5, 2026, 9:35 PM UTC`

#### Scenario: WEB-I18N-01.02 -- An invalid date shows Unknown

- GIVEN a policy whose `updated_at` value is `not-a-date`
- WHEN the policy detail renders
- THEN the updated time SHALL show the localized **Unknown** value
- AND the page SHALL NOT show `not-a-date`

#### Scenario: WEB-I18N-01.03 -- Not applicable replaces a bare hyphen

- GIVEN a platform policy row whose Would reject count does not apply to its effective mode
- WHEN the policies list renders
- THEN the cell SHALL show the localized **Not applicable** value
- AND no value cell on the page SHALL show only a hyphen

#### Scenario: WEB-I18N-01.04 -- A recorded seconds value keeps the shared format and time zone

- GIVEN a gateway whose `created_at` is `2026-10-05T21:35:25Z` and a browser in the `UTC` time zone with the `en` locale
- WHEN the gateway **Created** value renders through the shared date-and-time formatter with seconds
- THEN it SHALL read `Oct 5, 2026, 9:35:25 PM UTC`
- AND a policy audit finding time from the same instant, which has no recorded seconds reason, SHALL read `Oct 5, 2026, 9:35 PM UTC`

### Requirement: WEB-QUAL-01 -- Static Analysis

The web workspace SHALL run:

- TypeScript strict checking for browser, server, and tests;
- ESLint flat configuration with type-aware `typescript-eslint` rules;
- React Hooks and React Compiler lint rules;
- JSX accessibility rules;
- TanStack Query rules;
- FormatJS message rules; and
- Prettier verification.

Lint suppression SHALL be narrow and explain the violated rule's inapplicability. React Compiler MAY be piloted only after compatibility testing with React Router, PatternFly, Storybook, and the production build. It SHALL NOT be treated as a substitute for profiling, correct state ownership, or deliberate memoization.

**Verification:** Run all checks from the workspace root and introduce representative type, hook, accessibility, query, and message violations to confirm enforcement.

### Requirement: WEB-QUAL-02 -- Test Layers

The web console SHALL use:

- Vitest for unit and route/component integration tests;
- Testing Library and `user-event` for behavior through accessible user interactions;
- MSW for reusable request/response behavior at the network boundary;
- Storybook with interaction and accessibility checks for shared component states; and
- Playwright for end-to-end journeys in Chromium, Firefox, and WebKit.

Jest or Cypress SHALL NOT be added unless an accepted decision demonstrates a test requirement the selected tools do not meet.

Mocks SHALL preserve the API's production status codes, latency, authorization, validation, pagination, and error envelope. A test SHALL NOT claim end-to-end coverage when the BFF or API boundary is mocked.

At least one production-shaped integration test SHALL start the BFF with a recording upstream and exercise the same-origin API path used by the built browser. Browser route coverage SHALL include direct BFF navigation and refresh for every route shape, not only client-side navigation from `/`.

**Verification:** Inspect the test inventory and run representative suites. Confirm that contract drift in an API fixture produces a failure rather than being hidden by permissive mocks.

### Requirement: WEB-QUAL-03 -- Change and Release Gates

Every pull request affecting the web workspace SHALL pass frozen installation, dependency policy, formatting, lint, type checks, unit/integration tests, Storybook build and checks, a production build, a production-BFF API and direct-route smoke test, and critical Chromium journeys. The production smoke test SHALL fail when the browser's API namespace is not proxied, when a declared browser route returns a server 404, or when production gateway mapping supplies preview connection constants. Main/release verification SHALL add Firefox, WebKit, visual regression for critical layouts, pseudo-locale/RTL coverage, and the broader accessibility matrix required by `standards/ui/verification.spec.md`.

Automated accessibility checks SHALL use axe-compatible rules but SHALL NOT be reported as complete accessibility evidence. Manual keyboard, screen reader, zoom/reflow, touch, reduced-motion, and locale checks remain required at the risk-based cadence in the UI verification standard.

**Verification:** Inspect component-aware CI, stable summary gates, test artifacts, browser versions, exclusions, and release evidence.

### Requirement: WEB-DPLY-01 -- Reproducible Container

The web console SHALL build in a multi-stage container from digest-pinned images. The build stage SHALL use the pinned Node.js LTS and pnpm versions with a frozen lockfile. The runtime SHALL contain only the BFF production closure, built static assets, required metadata, and trusted certificates.

The runtime container and Kubernetes workload SHALL run as non-root, disallow privilege escalation, drop all capabilities, use the default seccomp profile, and use a read-only root filesystem with explicitly mounted writable paths only when required. It SHALL expose port 8080, define resource requests/limits, and provide independent liveness and readiness probes.

**Verification:** Rebuild from a clean checkout, inspect image contents and dependency closure, scan the image, start it with the production security context, and exercise probes and graceful shutdown.

### Requirement: WEB-DPLY-02 -- Assets and Runtime Configuration

Content-hashed static assets SHALL use long-lived immutable caching and compression. The application HTML and deployment configuration SHALL not use long-lived caching. Source maps SHALL be uploaded privately to the selected error system or retained as protected build artifacts; they SHALL NOT be publicly served by default.

`VITE_*` variables SHALL be treated as public compile-time constants and SHALL never contain credentials, tokens, private origins, or other secrets. Environment-specific server settings and sensitive configuration SHALL be read and validated by the BFF at runtime. Any browser-visible runtime configuration endpoint SHALL expose only an allowlisted, non-sensitive schema. Build identification is non-sensitive: the runtime configuration allowlist SHALL include the console build version stamped into the image and the API server build version relayed by the BFF from the API metadata endpoint. A missing, unreachable, or malformed version SHALL degrade to an `unknown` placeholder rather than disabling the console or its tracing configuration. The allowlist SHALL also include the optional `hsctl` release download location `hsctl_download_base_url` (`user-documentation.spec.md` WEB-UDOC-08) and the optional cost center lookup page `cost_center_lookup_url` (`platform-service-accounts.spec.md` WEB-PSA-10).

No service worker or offline mutation queue SHALL ship initially. The public web app manifest (`hsctl-browser-terminal.spec.md` WEB-TERM-11) registers no service worker. Either feature requires an explicit cache invalidation, privacy, session-transition, update, conflict, and recovery design.

**Verification:** Inspect built JavaScript, source maps, cache headers, compressed responses, runtime configuration, and browser caches before and after logout and deployment replacement.

### Requirement: WEB-SEC-01 -- Browser Security Headers

The BFF SHALL set a reviewed Content Security Policy, frame-ancestor restriction, MIME sniffing protection, referrer policy, permissions policy, and HSTS where TLS deployment permits it. CSP SHALL begin in report-only mode while third-party and framework behavior is inventoried, then become enforcing before production release. Unsafe script execution and unbounded third-party origins SHALL NOT be accepted as permanent defaults. The SPA document CSP SHALL include `worker-src 'self'` and `manifest-src 'self'` and SHALL NOT allow WebAssembly compilation; only the `hsctl` terminal worker script response SHALL allow `'wasm-unsafe-eval'` (`hsctl-browser-terminal.spec.md` WEB-TERM-10). No CSP SHALL allow `'unsafe-eval'`.

Inline styles are a reviewed exception: `style-src` and `style-src-attr` SHALL allow `'unsafe-inline'` and SHALL NOT list style hashes (browsers ignore `'unsafe-inline'` when a hash is present). The PatternFly code editor (UIS-PFLY-11) embeds Monaco, which positions view lines with `style` attributes and injects syntax token colours as a runtime `<style>` element with no nonce support. Under a hash-only style policy the editor stacks every line at the top and shows no syntax highlighting. `script-src` SHALL stay hash-only.

User- or API-provided text SHALL render as text by default. Raw HTML rendering requires sanitization, a documented need, and adversarial tests. URLs, redirects, downloads, and external links SHALL use allowlisted schemes and destinations appropriate to their purpose.

**Verification:** Run header and CSP tests, inject representative markup and URL payloads, and review CSP reports. Confirm that framing and cross-origin data access fail as designed.

### Requirement: WEB-OBS-01 -- User and Web Performance Signals

The browser SHALL report Core Web Vitals using `web-vitals` and SHALL measure critical-task completion, failure, abandonment, client errors, and recovery outcomes required by `standards/ui/trust-performance.spec.md`. Metrics SHALL use stable route templates rather than raw identifiers and SHALL exclude query strings, secrets, user-entered values, tokens, and sensitive resource content.

Domain and critical-task facts SHALL enter through the typed, fan-out probe publisher required by `standards/ui/domain-observability.spec.md`. Browser application code SHALL NOT bypass it with raw console, logging, analytics, metrics, or tracing calls.

Performance budgets SHALL cover route JavaScript, CSS, initial data, long tasks, and task-specific latency on representative devices, networks, and data volumes. The Core Web Vitals thresholds and percentile rules in the UI performance standard are release requirements.

**Verification:** Inspect emitted events and dimensions, simulate client errors and task failures, and compare field dashboards and lab diagnostics with declared budgets.

### Requirement: WEB-OBS-02 -- Server Telemetry and Correlation

The BFF SHALL emit structured logs, metrics, and traces with request and trace correlation. It SHALL propagate W3C trace context to the API, record sanitized route templates and upstream outcome, and export telemetry through the repository's supported OpenTelemetry/OTLP path. Raw session identifiers, authorization headers, cookies, tokens, user input, and sensitive API bodies SHALL NOT be logged or attached to telemetry.

BFF domain facts SHALL use the same probe contract and fan-out boundary. Framework-managed technical access instrumentation MAY remain an infrastructure concern, but it SHALL NOT substitute for use-case and domain-outcome probes.

Browser errors and metrics SHOULD be accepted through a same-origin BFF endpoint. Experimental browser OpenTelemetry auto-instrumentation SHALL NOT be a foundational dependency; adoption requires a privacy, stability, bundle, and value assessment.

**Verification:** Follow a request from browser signal through BFF and API telemetry, trigger each failure class, and inspect exported data for correlation and prohibited values.

### Requirement: WEB-API-01 -- UI-Supporting API Contracts

Before a feature relies on them, the HyperShell API SHALL define and test:

- a gateway connection list containing a stable identifier, display name, readiness, creation timestamp, gateway endpoint, console URL, OIDC issuer, OIDC client ID, and OIDC audience;
- gateway list, search, pagination, sort, and filter semantics, including page size (default 20, max 100), page number, search query (filters by name or ID), sort field and direction, and response metadata (page, size, total count);
- a default list order of creation timestamp descending with a stable secondary order by gateway identifier, applied before pagination and used whenever the request specifies no explicit sort, so that each page belongs to one globally ordered newest-first result set and equal creation timestamps are deterministic across pages;
- a "my gateways" ownership filter parameter that, when set, restricts the list to gateways the authenticated caller owns (the caller holds `gateway:owner`), matched by the caller's stable identity against the authoritative owner bindings rather than a display name, applied before pagination so the returned items, total, and page count reflect the filtered set, and composable with the search query and sort;
- a browser-safe existence flag in the gateway list response metadata that reports whether the caller's full authorized gateway list (before search, optional filters, and the ownership filter) contains at least one gateway the caller does not own, computed server-side with a bounded authorization-scoped existence query rather than by enumerating pages, so the console can decide whether to show the "Show only my gateways" switch (WEB-UIEX-07) without downloading every page;
- platform:admin users SHALL receive all gateways; other users SHALL receive only gateways where they have `gateway:owner`, `gateway:admin`, or `gateway:viewer` bindings; the ownership filter and the existence flag SHALL operate only over this authorized set and SHALL NOT disclose the existence of gateways the caller is not authorized to see (`security/rbac-enforcement.spec.md`, SEC-RBAC-10);
- the set of gateways the caller OWNS (the caller holds `gateway:owner`) SHALL exclude soft-deleted gateways, exactly as the authorized (accessible) set excludes them, so the owned set is always a SUBSET of the caller's accessible (non-deleted) set; a gateway whose `gateway:owner` binding is still live but whose gateway row is soft-deleted SHALL NOT be counted as owned. Both the "my gateways" ownership filter and the authorized-set existence flag SHALL be derived from this invariant, so the existence flag (whether the accessible set contains at least one gateway the caller does not own) is computed against sets where owned is a subset of accessible and a soft-deleted gateway can never corrupt it;
- a managed-cluster placement list containing a stable identifier, display name, and status;
- gateway provisioning, renaming, and deletion contracts;
- gateway-scoped service-account list, create, get, revoke, and delete contracts;
- one-time service-account credential delivery, repeatable non-secret setup metadata, and browser-safe service-account capability metadata;
- authorization behavior and browser-safe capability/permission metadata;
- stable error envelopes with field errors and a support-safe operation identifier;
- idempotency or duplicate-submission behavior for consequential creates;
- optimistic concurrency through an ETag, version, or equivalent precondition contract; and
- lifecycle phase and terminal-state semantics suitable for bounded refresh.

The UI SHALL NOT infer authorization solely from object visibility, guess whether a write conflicted from timestamps, or invent terminal states not defined by the API. An authenticated event contract is required before replacing polling with SSE or WebSockets.

The API server scopes gateway visibility by per-gateway RoleBindings and the platform:admin global role -- the gateway list returns gateways where the authenticated user has a `gateway:owner` or `gateway:viewer` binding, or ALL gateways if the user has the `platform:admin` role (see [`security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)). The provisioning action SHALL be available in the primary gateway experience. The gateway provisioning form SHALL NOT collect OIDC configuration -- the control plane auto-provisions Keycloak OIDC clients and populates OIDC fields when a gateway is created. Gateway provisioning requires the `gateway:creator` role (from Keycloak); the creator automatically becomes `gateway:owner` on the new gateway, which provides admin-tier access via the OIDC Role Bridge (see [`platform/openshell-gateway-keycloak.spec.md`](../platform/openshell-gateway-keycloak.spec.md)).

The gateway table SHALL display each gateway's backend-resolved managed-cluster name in a sortable Cluster column. The provisioning form SHALL submit only a gateway name and a placement intent as defined in [`gateway-provision-placement.spec.md`](./gateway-provision-placement.spec.md) (WEB-PLC-01); it SHALL NOT present a cluster selector and SHALL NOT submit a user-selected `cluster_id`, and the backend SHALL resolve and assign the concrete cluster identifier, or late-bind the gateway when no cluster matches the selector yet (WEB-PLC-07). The form SHALL NOT collect a Kubernetes namespace because the API server owns its assignment. Preview OIDC and console values MAY support design work, but production builds SHALL NOT use those placeholders as operational defaults.

**Verification:** Run API contract tests and exercise permissions, the initial globally visible gateway list, the default newest-first order with its stable identifier tiebreak applied before pagination, the "my gateways" ownership filter applied before pagination with accurate totals and composed with search and sort, the authorized-set existence flag computed without enumerating pages and without disclosing unauthorized gateways, managed-cluster search and placement, provisioning, valid, empty, unchanged, conflicting, and failed renames from both entry points, confirmed and cancelled deletion from both entry points, deletion failure and duplicate submission, invalid filters, duplicate creates, stale updates, lifecycle transitions, and error mapping through the BFF and UI. Verify that rename sends only the trimmed name; provisioning submits a placement intent rather than a user-selected cluster identifier (per `gateway-provision-placement.spec.md`); the create request omits namespace; the response contains an API-assigned namespace and a backend-resolved cluster; and the provisioning form does not expose a cluster selector or a namespace field.

## Design Decisions

| Decision                                                         | Rationale                                                                                                                                                                                                                                 |
| ---------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| React Router Framework Mode in SPA configuration                 | Typed routes, route splitting, data/error boundaries, and an upgrade path without requiring SSR                                                                                                                                           |
| Same-origin BFF                                                  | Keeps OAuth tokens out of browser JavaScript and centralizes sessions, CSRF, proxy controls, headers, and runtime configuration                                                                                                           |
| pnpm root workspace                                              | Strict dependency visibility, reliable local SDK linking, one lockfile, efficient installs, and supply-chain controls that align with repository policy                                                                                   |
| TanStack Query for REST state                                    | Purpose-built asynchronous cache, invalidation, cancellation, retry, and refresh behavior without a general global store                                                                                                                  |
| PatternFly 6 only                                                | Matches HyperShell standards and prevents competing component/token systems                                                                                                                                                               |
| Vite, Vitest, Storybook Vite, and Playwright                     | One compatible build/test model with fast component feedback and real multi-browser coverage                                                                                                                                              |
| React Intl from the start                                        | Prevents English-only strings and layout assumptions from becoming an expensive later migration                                                                                                                                           |
| Native `Intl` before a date library                              | Covers display/localization needs without a broad dependency until a missing capability is demonstrated                                                                                                                                   |
| REST/OpenAPI SDK rather than GraphQL or Axios                    | Reuses the existing typed API contract and Fetch transport without adding another protocol or request stack                                                                                                                               |
| Adaptive polling for initial lifecycle refresh                   | The current REST API has no authenticated browser event contract; bounded polling meets the immediate need                                                                                                                                |
| One gateway management experience                                | A single gateway list makes connection and provisioning workflows easy to find without introducing premature audience or navigation boundaries                                                                                            |
| Private reusable gateway management UI workspace package         | Establishes one canonical gateway experience that the standalone console hosts today and another product can embed later without coupling feature code to a shell, router, authentication implementation, or mutable global configuration |
| Placement intent over cluster selection                          | The provisioning form submits a capability-label selector rather than a user-selected cluster; the backend resolves and assigns the concrete cluster (see `gateway-provision-placement.spec.md`)                                            |
| No general client-state store initially                          | URL state, local React state, Context, and TanStack Query have clear non-overlapping ownership                                                                                                                                            |
| No SSR, RSC, service worker, or offline mutation queue initially | The authenticated console has no current SEO/offline requirement that justifies their operational and security complexity                                                                                                                 |
| TypeScript 6 before TypeScript 7                                 | Uses the stable tool API supported across lint, build, test, and generated-code tooling; upgrade follows ecosystem readiness                                                                                                              |
| React Compiler linting before compiler rollout                   | Finds incompatible patterns while allowing profiling and framework/design-system compatibility to establish value                                                                                                                         |

## Primary Basis

- [React: Build a React app from scratch](https://react.dev/learn/build-a-react-app-from-scratch)
- [React versions](https://react.dev/versions)
- [React Router modes](https://reactrouter.com/start/modes)
- [React Router SPA mode](https://reactrouter.com/how-to/spa)
- [Vite build guidance](https://vite.dev/guide/build)
- [Vite environment variables and modes](https://vite.dev/guide/env-and-mode)
- [PatternFly development guidance](https://www.patternfly.org/get-started/develop/)
- [TanStack Query important defaults](https://tanstack.com/query/latest/docs/framework/react/guides/important-defaults)
- [TanStack Query router prefetching](https://tanstack.com/query/latest/docs/framework/react/guides/prefetching)
- [pnpm workspaces](https://pnpm.io/workspaces)
- [pnpm dependency-resolution security settings](https://pnpm.io/settings/dependency-resolution)
- [pnpm frozen installation](https://pnpm.io/cli/install)
- [Node.js Corepack lifecycle](https://nodejs.org/download/release/latest-v25.x/docs/api/corepack.html)
- [OAuth 2.0 for browser-based applications](https://datatracker.ietf.org/doc/draft-ietf-oauth-browser-based-apps/)
- [OWASP Session Management Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html)
- [OWASP Cross-Site Request Forgery Prevention Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html)
- [React Intl](https://formatjs.github.io/docs/react-intl/)
- [Testing Library guiding principles](https://testing-library.com/docs/guiding-principles/)
- [Mock Service Worker](https://mswjs.io/)
- [Playwright browsers and installation](https://playwright.dev/docs/intro)
- [Playwright accessibility testing](https://playwright.dev/docs/accessibility-testing)
- [Storybook accessibility testing](https://storybook.js.org/docs/writing-tests/accessibility-testing)
- [Core Web Vitals](https://web.dev/articles/vitals)
- [OpenTelemetry JavaScript status](https://opentelemetry.io/docs/languages/js/)
