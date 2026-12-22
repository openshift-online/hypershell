# OpenShell Gateway Routing Transitional Specification

**ID prefix:** OSG-RTXT
**Status:** Transitional
**Amends:** `openshell-gateway-routing.spec.md` (OSG-ROUT-13, scenario
OSG-ROUT-13.05) for `managed` gateways with service exposure enabled
(`sandbox-service-exposure.spec.md`)

> **Transitional.** From OpenShell v0.1.13-rhaiv.1, a dedicated supervisor
> registers its application endpoint with the gateway when it authenticates at
> startup, and service discovery publishes a sandbox's routes only after that
> registration. A supervisor that started under an earlier gateway release
> registered nothing, and it does not authenticate again while it keeps
> running. So when a managed gateway moves across that release, the services of
> its running sandboxes leave application ingress until each sandbox restarts.
> Sandboxes started after the move register at startup, so this is not part of
> the desired end state.
>
> **Remove when:** on every cluster that runs HyperShell gateways, no pod runs
> a `supervisor` container from an OpenShell release before v0.1.13-rhaiv.1.
>
> **Check:** on every such cluster, this command prints no image whose tag is
> older than `v0.1.13-rhaiv.1`:
>
> ```bash
> kubectl get pods -A -o json \
>   | jq -r '.items[].spec.containers[] | select(.name == "supervisor") | .image' \
>   | sort -u
> ```
>
> **On removal:**
>
> 1. Delete this file and its `OSG-RTXT` row in `specs/ids.md`.
> 2. Add its IDs to the Retired IDs table in `specs/id-rename-map.md`.
> 3. Delete the one-line `OSG-RTXT` note in `openshell-gateway-routing.spec.md`
>    (OSG-ROUT-13).
> 4. Run `make check`. It fails on every `Verifies:` marker that still names an
>    `OSG-RTXT` ID. Delete those test cases and the ID from each marker.

---

## Purpose

OSG-ROUT-13 requires an upgraded gateway to keep serving the services of
sandboxes that were created on the previous release. On a `managed` gateway with
service exposure enabled, application ingress serves only the routes that
OpenShell service discovery reports (OSG-SVCX-06). This file states the one
upgrade where that continuity does not hold, and what restores it.

## Requirements

### Legacy compatibility: OSG-RTXT-01 -- Sandboxes Started Before Supervisor Endpoint Registration

This requirement applies to a `managed` gateway with service exposure enabled
that moves from an OpenShell release before v0.1.13-rhaiv.1 to v0.1.13-rhaiv.1
or later through its target bundle (PLAT-DATA-33). A sandbox whose running
supervisor started before the move is a **pre-registration sandbox**.

- The continuity rule of OSG-ROUT-13 SHALL NOT apply to a pre-registration
  sandbox until the sandbox restarts. Until then, OpenShell withholds its routes
  from discovery, and application ingress withdraws them when their route lease
  expires (OSG-SVCX-06).
- After a pre-registration sandbox restarts, application ingress SHALL serve its
  exposed services again, with the access policy that its services had before.
- The controller SHALL NOT restart a pre-registration sandbox, delete its pod or
  change its images to restore routing (OSG-SVCX-03). The sandbox's owner
  restarts it.
- Sandboxes that start after the move SHALL serve their exposed services as
  OSG-ROUT-13 requires.
- On `shared` and `operator` gateways, gateway-mediated service routing does not
  use supervisor endpoint registration, and OSG-ROUT-13 applies unchanged.

#### Scenario: OSG-RTXT-01.01 -- Restart restores the services of a pre-registration sandbox

- GIVEN a `managed` gateway with exposure enabled on an OpenShell release before v0.1.13-rhaiv.1
- AND a running sandbox that serves an exposed HTTP service through application ingress
- WHEN the gateway moves to v0.1.13-rhaiv.1 or later through its target bundle
- THEN the controller SHALL NOT restart the sandbox
- AND after the owner restarts the sandbox, a request to the service host with a valid platform credential SHALL succeed through application ingress

#### Scenario: OSG-RTXT-01.02 -- Sandboxes created after the move are served

- GIVEN a `managed` gateway with exposure enabled that moved to v0.1.13-rhaiv.1 or later
- WHEN a new sandbox exposes an HTTP service
- THEN a request to the service host with a valid platform credential SHALL succeed through application ingress without a restart

## Related Specs

- [`openshell-gateway-routing.spec.md`](openshell-gateway-routing.spec.md) -- OSG-ROUT-13
- [`sandbox-service-exposure.spec.md`](sandbox-service-exposure.spec.md) -- OSG-SVCX-03, OSG-SVCX-06, OSG-SVCX-17
- [`data-model.spec.md`](data-model.spec.md) -- PLAT-DATA-33
