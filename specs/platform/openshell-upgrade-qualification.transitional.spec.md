# OpenShell Upgrade Qualification Transitional Specification

**ID prefix:** CICD-UPQT
**Status:** Transitional
**Amends:** `openshell-upgrade-qualification.spec.md` (fixture matrix, CICD-UPQ-03, CICD-UPQ-08, CICD-UPQ-14)

> **Transitional.** Managed gateways that existed before managed sandbox
> service exposure can keep gateway-mediated service routing until an explicit
> cutover or opt-out
> ([`sandbox-service-exposure.transitional.spec.md`](./sandbox-service-exposure.transitional.spec.md),
> OSG-SVXT). While such gateways can exist, every OpenShell bump must show that
> their routing survives the upgrade, that the cutover still works, and that
> nothing turns gateway forwarding on again. This file defines the legacy
> fixture and the gateway HTTP probe that test this. It is not part of the
> desired end state.
>
> **Remove when:** the OSG-SVXT transitional spec is removed.
>
> **Check:** from the repository root, this command prints `removed`:
>
> ```bash
> test -e specs/platform/sandbox-service-exposure.transitional.spec.md || echo removed
> ```
>
> **On removal:**
>
> 1. Delete this file and its `CICD-UPQT` row in `specs/ids.md`.
> 2. Add its IDs to the Retired IDs table in `specs/id-rename-map.md`.
> 3. Delete the legacy fixture row from the fixture matrix, the
>    `CICD-UPQT` entries from the service exposure verdict scope (CICD-UPQ-14),
>    the transitional notes in `openshell-upgrade-qualification.spec.md`, and the
>    legacy rows of the managed-mode routing matrix (CICD-UPQ-03).
> 4. Delete the legacy fixture, the legacy-origin stack, the
>    `UPGRADE_TEST_LEGACY_REF` setting and the gateway HTTP probe from
>    `scripts/openshell-upgrade-test/`, and their rows in the required check set.
>    Delete the legacy fixture from the `test-openshell-upgrade` skill.
> 5. Run `make check`. It fails on every `Verifies:` marker that still names a
>    `CICD-UPQT` ID. Delete those test cases and the ID from each marker.

---

## Purpose

A legacy managed gateway is a `managed` gateway whose routing record is
`legacy` (OSG-SVXT-01). The candidate stack cannot create one through the API,
because a new managed gateway gets the record `disabled`. This file defines how
the live qualification run creates disposable legacy fixtures, which checks run
on them, and the one place where a gateway HTTP probe is valid evidence.

## Terminology

| Term | Meaning |
|------|---------|
| **Legacy-origin stack** | An API server and controller build from before the routing record (OSG-SVXT-01). It renders `enable_gateway_service_routing = true` for every gateway. |
| **Legacy fixture** | A managed fixture gateway that the legacy-origin stack creates, with a sandbox that serves a service through its gateway-mediated URL. |

## Requirements

### Legacy compatibility: CICD-UPQT-01 -- Legacy Fixture Survives the Upgrade

The run SHALL create two legacy fixtures, L1 and L2, on a permitted cluster with
the legacy-origin stack, and then roll in the old stack, so that the controller
establishes each routing record as `legacy` by observation (OSG-SVXT-01). The
harness SHALL NOT write a routing record directly.

The legacy-origin stack is built from `UPGRADE_TEST_LEGACY_REF`. The setting is
optional. Its default is the newest commit in the first-parent history of the
base branch that does not contain the routing record.

The legacy-origin stack renders `enable_gateway_service_routing = true` for
every gateway, and OSG-SVXT-03 forbids deploying such a build on an installation
that has a gateway whose routing record is `disabled`. Therefore the run SHALL
roll in the legacy-origin stack before it creates any non-legacy fixture, and
only when the installation under test has no non-deleted gateway whose routing
record is `disabled`, including fixtures of this run. Otherwise it SHALL NOT
roll in the legacy-origin stack, and SHALL record the legacy checks as `SKIP`
with that reason, which makes the run `INCOMPLETE`.

For L1, before and after the candidate upgrade, and after a forced reapply and a
controller restart on the candidate stack, the run SHALL record:

- the routing record is `legacy` and `service_exposure_state` is
  `legacy_routing`;
- the rendered `gateway.toml` contains `enable_gateway_service_routing = true`,
  set explicitly in the values when the upgrade changed the chart version or the
  bundle (OSG-SVXT-01);
- a gateway HTTP probe for the service's gateway-mediated URL returns the
  run-unique value of the service;
- the application Gateway serves no route for L1.

This is the only use of a gateway HTTP probe as positive evidence. It proves
that legacy routing survives. It SHALL NOT count as evidence of active exposure
(CICD-UPQ-08).

#### Scenario: CICD-UPQT-01.01 -- No implicit cutover during the upgrade

- GIVEN legacy fixture L1 on the old stack, serving service `web` through its gateway-mediated URL
- WHEN L1 moves to the candidate bundle and the controller reconciles it
- THEN the routing record SHALL remain `legacy`
- AND the gateway HTTP probe SHALL return the run-unique value of `web`
- AND no application route SHALL exist for L1

#### Scenario: CICD-UPQT-01.02 -- Unsafe installation for the legacy-origin stack

- GIVEN an installation with a non-deleted gateway whose routing record is `disabled`, created by this run or by anyone else
- WHEN the run reaches the legacy fixture setup
- THEN it SHALL NOT roll in the legacy-origin stack
- AND it SHALL record the legacy checks as `SKIP` with the reason, and the run verdict SHALL be `INCOMPLETE`

#### Scenario: CICD-UPQT-01.03 -- Legacy fixtures come first

- GIVEN a disposable installation with no gateway
- WHEN a complete run starts
- THEN the run SHALL create L1 and L2 with the legacy-origin stack and roll in the old stack before it creates the inactive, active or opt-out fixture
- AND no fixture of the run SHALL exist while the legacy-origin stack runs, other than L1 and L2

### Legacy compatibility: CICD-UPQT-02 -- Explicit Cutover Keeps Gateway Forwarding Off

The run SHALL cut over both legacy fixtures through the cutover review and a
confirmed `POST /api/hypershell/v1/gateways/{id}/services/cutover` as the
fixture's owner (OSG-SVXT-02): L2 on the old stack before the upgrade, and L1
on the candidate stack after CICD-UPQT-01. For each, after the cutover, the run
SHALL record:

- the routing record is `disabled`, and the rendered `gateway.toml` contains
  `enable_gateway_service_routing = false`;
- the gateway HTTP probe no longer returns the run-unique value;
- the service passes the active exposure probe (CICD-UPQ-08), after a restart
  through OSG-SVCX-17 when the review lists its sandbox as needing one.

The run SHALL then record that `enable_gateway_service_routing = false` stays in
every rendered `gateway.toml`, and that the gateway HTTP probe stays without the
run-unique value:

- for L2, through the candidate upgrade, a forced reapply and a controller
  restart;
- for L1, through a forced reapply (a `target_bundle` value with a `#token`)
  and a controller restart on the candidate stack.

#### Scenario: CICD-UPQT-02.01 -- Upgrade after cutover keeps forwarding off

- GIVEN legacy fixture L2 that was cut over on the old stack
- WHEN L2 moves to the candidate bundle
- THEN every rendered `gateway.toml` SHALL contain `enable_gateway_service_routing = false`
- AND the gateway HTTP probe SHALL NOT return the run-unique value
- AND the service SHALL pass the active exposure probe

#### Scenario: CICD-UPQT-02.02 -- Reconciliation after cutover keeps forwarding off

- GIVEN legacy fixture L1 that was cut over on the candidate stack
- WHEN the run forces a reapply and restarts the controller
- THEN the routing record SHALL remain `disabled`
- AND no rendered `gateway.toml` SHALL contain `enable_gateway_service_routing = true`

## Related Specs

- [`openshell-upgrade-qualification.spec.md`](./openshell-upgrade-qualification.spec.md) -- CICD-UPQ-03, CICD-UPQ-08, CICD-UPQ-14
- [`sandbox-service-exposure.transitional.spec.md`](./sandbox-service-exposure.transitional.spec.md) -- OSG-SVXT-01 to OSG-SVXT-03
- [`sandbox-service-exposure.spec.md`](./sandbox-service-exposure.spec.md) -- OSG-SVCX-17
