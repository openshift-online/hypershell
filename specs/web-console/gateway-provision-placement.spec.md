# Gateway Provision Placement Specification

## Purpose

Define the placement choices presented while provisioning an OpenShell gateway and the server-side resolution of those choices to a concrete `ManagedCluster`. ManagedClusters self-declare independent capability labels, and placement uses match-all label selectors rather than a hard-coded provider-by-network matrix. The provision form SHALL keep the user-facing provider and network choices, map them to selectors, and submit placement intent rather than a cluster identifier. The backend SHALL randomly select a matching eligible cluster and persist its identifier on the created gateway. When no eligible cluster matches, the backend SHALL NOT reject the create: the gateway is created unplaced and late-bound to a matching cluster when one appears (WEB-PLC-07), which lets a declarative Gateway that declares only a selector import before any matching cluster is connected.

The provision page follows the approved `create-flow`, `form-section`, and `placement-choice` patterns (`specs/web-console/patterns/`). The production design-review states are the `Production/Gateways/Create gateway` stories in `components/web-console/app/features/gateways/gateway-create.stories.tsx`, which WEB-PLC-14 lists. The design reference mockup is `specs/web-console/mockups/gateways/provision-gateway.stories.tsx` (design intent, not a contract).

## Requirements

### Requirement: WEB-PLC-01 -- Placement Intent Contract

The gateway provision request SHALL contain the gateway name and one of these placement intents:

- `{ selector: ["network/vpn", "provider/aws"] }`
- `{ selector: ["network/public", "provider/aws" | "provider/ibm"] }`
- `{ selector: ["provider/kind"] }` (Kind local development)

A managed-placement intent MAY also carry `excludedSelector`, a non-empty array of capability labels that a candidate cluster SHALL NOT advertise. The required selector and excluded selector SHALL both be validated, normalized, and persisted. This negative selector is required for workflows such as homepage Quick create that must choose IBM Cloud public placement without Kata.

The client SHALL NOT submit a user-selected `cluster_id`. The backend SHALL resolve and assign the concrete `cluster_id` before creating the gateway.

#### Scenario: WEB-PLC-01.01 -- Public AWS placement is submitted as intent

- GIVEN the user enters a valid gateway name
- AND selects Public and Amazon Web Services
- WHEN the user submits the form
- THEN the request SHALL contain `selector: ["network/public", "provider/aws"]`
- AND the request SHALL NOT contain a concrete `cluster_id`

#### Scenario: WEB-PLC-01.03 -- Public IBM placement is submitted as intent

- GIVEN the user enters a valid gateway name
- AND selects Public
- AND selects IBM Cloud
- WHEN the user submits the form
- THEN the request SHALL contain `selector: ["network/public", "provider/ibm"]`
- AND, when the user selects the default runtime instead of Kata, the request SHALL contain `excludedSelector: ["runtime/kata"]`
- AND the request SHALL NOT contain a concrete `cluster_id`

#### Scenario: WEB-PLC-01.06 -- Kata is submitted as an explicit requirement

- GIVEN the user enters a valid gateway name
- AND selects Public and IBM Cloud
- AND selects Yes, use Kata
- WHEN the user submits the form
- THEN the request SHALL contain `selector: ["network/public", "provider/ibm", "runtime/kata"]`
- AND the request SHALL NOT contain `excludedSelector`

#### Scenario: WEB-PLC-01.04 -- VPN placement is submitted as AWS intent

- GIVEN the user enters a valid gateway name
- AND selects VPN
- WHEN the user submits the form
- THEN the request SHALL contain `selector: ["network/vpn", "provider/aws"]`
- AND the request SHALL NOT contain a concrete `cluster_id`

#### Scenario: WEB-PLC-01.05 -- Public IBM placement excludes Kata

- GIVEN a workflow requires Public IBM Cloud placement without Kata
- WHEN the client submits a managed placement intent
- THEN the request SHALL contain `selector: ["network/public", "provider/ibm"]`
- AND the request SHALL contain `excludedSelector: ["runtime/kata"]`

### Requirement: WEB-PLC-02 -- Network Visibility Selection

The provision form SHALL present the question "Does the gateway need to reach GitLab or other internal Red Hat services?" with mutually exclusive choices labeled "No" and "Yes (requires Red Hat VPN)". The form SHALL require exactly one answer before submission. "No" SHALL map to Public and "Yes" SHALL map to VPN. When both Public and VPN are available and the user has not made a choice, "No" SHALL be selected by default. When only one network is available, the corresponding answer SHALL be selected automatically.

#### Scenario: WEB-PLC-02.01 -- Network visibility is required

- GIVEN the gateway name is valid
- AND neither VPN nor Public is selected
- WHEN the user activates Provision gateway
- THEN the form SHALL identify network visibility as required
- AND no provision request SHALL be sent

#### Scenario: WEB-PLC-02.02 -- Internal-services answers are mutually exclusive

- GIVEN "No" is selected
- WHEN the user selects "Yes (requires Red Hat VPN)"
- THEN "Yes" SHALL become selected
- AND "No" SHALL become unselected

### Requirement: WEB-PLC-03 -- Provider Selection

The provision form SHALL present AWS and IBM Cloud as mutually exclusive choices. The form SHALL require exactly one provider before submission.

The provider choices SHALL be labeled "IBM (default)" and "AWS (For workloads that rely heavily on AWS services or data)" and include the following preview-card guidance:

- IBM Cloud: "General-purpose workloads with no special network or data needs."
- AWS: "For publicly accessible workloads that rely heavily on AWS services or data."
- Kata: "For workloads that require special security considerations."

The internal-services "Yes" choice SHALL communicate that it requires Red Hat VPN, and the VPN preview SHALL use the feature label "Red Hat VPN required".

IBM Cloud SHALL be selected by default when Public becomes active when its selector is available. When VPN becomes active, the form SHALL select an available provider. A provider SHALL be disabled only when no connected cluster matches the corresponding provider and network selector.

When Public is the default network, IBM Cloud SHALL be the default provider when available. When only one provider is available for the selected network, that provider SHALL be selected automatically.

#### Scenario: WEB-PLC-03.01 -- Public defaults to IBM Cloud

- GIVEN the user selects Public
- AND a connected cluster matches `provider/ibm` and `network/public`
- WHEN the provider controls render
- THEN IBM Cloud SHALL be selected
- AND Amazon Web Services SHALL be unselected

#### Scenario: WEB-PLC-03.02 -- VPN provider choices follow capabilities

- GIVEN the user selects VPN
- WHEN the provider controls render
- THEN each provider SHALL be enabled only when a connected cluster matches its provider and `network/vpn` labels
- AND the form SHALL select an available provider when one exists

#### Scenario: WEB-PLC-03.03 -- Provider is required

- GIVEN a network visibility is selected
- AND neither AWS nor IBM Cloud is selected
- WHEN the user activates Provision gateway
- THEN the form SHALL identify provider as required
- AND no provision request SHALL be sent

### Requirement: WEB-PLC-04 -- Placement Availability

The form SHALL obtain placement availability from current managed-cluster capability data. It SHALL send the finite set of selectors rendered by the form in one batch request. A request selector MAY include an excluded-selector set. The response SHALL contain one result per normalized selector, including whether at least one registered cluster with a connected control plane contains every required label and none of the excluded labels. The response SHALL NOT expose an enumerated `aws_public`, `aws_vpn`, `ibm_public`, or `ibm_vpn` matrix.

The form SHALL disable a provider for the selected network when no eligible cluster matches that pair. When neither provider is available for a network, the form SHALL disable that network choice. Each disabled choice SHALL show the reason it is unavailable as visible helper text next to the choice, associated with the choice for assistive technology (WEB-PLC-10). The reason SHALL NOT be available only in a hover tooltip or only as visually hidden text (`patterns/placement-choice.md`: disabled choices expose the reason both visually and to assistive technology).

While placement availability loads, the form SHALL render PatternFly `Skeleton` placeholders in the place and approximate shape of the placement choices, not a spinner and not disabled choices. The placeholders SHALL keep the space that the loaded choices take, so the layout does not shift when the data arrives, and SHALL carry a localized screen-reader label that says placement availability is loading. The gateway name field and the page actions SHALL stay usable while availability loads.

When the availability request fails, the form SHALL replace the placeholders with the placement choices, disabled, and SHALL show the existing inline warning alert that placement availability could not be loaded and that cloud placement is disabled until availability can be verified. Each disabled choice SHALL show the visible reason that availability could not be checked; it SHALL NOT say that the choice is unavailable for the selected placement, because the console does not know whether a matching cluster exists.

When VPN is unavailable but Public is available, VPN SHALL remain visible as a disabled choice with its unavailability reason. This state is represented by the production `VpnUnavailable` story.

Placement availability SHALL NOT depend on CPU, memory, pod usage, or other capacity data.

The form SHALL load placement availability automatically when it opens. The form SHALL refresh placement availability after a placement-related submission error. The form SHALL NOT require a separate manual refresh or Retry control.

A placement pair that becomes unavailable before submission SHALL NOT be rejected by the backend; the Gateway SHALL be created unplaced in the `Pending` phase and late-bound when a matching cluster appears (WEB-PLC-07). The form MAY surface the resulting awaiting-placement status so the user understands the Gateway is waiting for a matching cluster.

The provision preview card SHALL render only after placement availability has loaded and the currently selected network/provider pair is available. It SHALL NOT render a default managed recommendation while availability is loading, when no managed placement is available, or for Kind-only development.

#### Scenario: WEB-PLC-04.01 -- AWS is unavailable for Public

- GIVEN no eligible AWS cluster matches Public
- AND an eligible IBM Cloud cluster matches Public
- WHEN the user selects Public
- THEN AWS SHALL be disabled
- AND IBM Cloud SHALL remain selectable

#### Scenario: WEB-PLC-04.02 -- IBM Cloud VPN availability is data-driven

- GIVEN no connected cluster has both `provider/ibm` and `network/vpn`
- AND the user selects VPN
- WHEN the provider controls render
- THEN IBM Cloud SHALL be disabled
- AND the form SHALL communicate that no eligible cluster matches the choice

#### Scenario: WEB-PLC-04.03 -- A new capability combination needs no schema change

- GIVEN a connected cluster registers `provider/ibm` and `network/vpn`
- WHEN the form requests availability for that selector
- THEN the selector SHALL be available
- AND no gateway API schema or placement code change SHALL be required

#### Scenario: WEB-PLC-04.04 -- Both managed networks are unavailable

- GIVEN no eligible AWS or IBM Cloud cluster matches Public or VPN
- WHEN the provision form renders
- THEN Public and VPN SHALL be disabled
- AND the form SHALL explain that no managed placement is currently available
- AND the Provision gateway button SHALL remain enabled

#### Scenario: WEB-PLC-04.05 -- Capacity data does not affect availability

- GIVEN an eligible IBM Cloud cluster matches Public
- AND capacity data for that cluster is unavailable
- WHEN the provider controls render
- THEN IBM Cloud SHALL remain selectable

#### Scenario: WEB-PLC-04.06 -- Availability loading shows skeleton choices

- GIVEN the placement availability request has not settled
- WHEN the provision form renders
- THEN skeleton placeholders SHALL take the place of the placement choices
- AND no spinner and no disabled placement choice SHALL be shown
- AND the gateway name field SHALL accept input
- AND when availability arrives, the choices SHALL replace the placeholders in the same space

#### Scenario: WEB-PLC-04.07 -- Availability error disables choices with a visible reason

- GIVEN the placement availability request fails
- WHEN the provision form renders
- THEN the inline warning alert about placement availability SHALL be shown
- AND the network choices SHALL be disabled
- AND each disabled choice SHALL show the visible reason that availability could not be checked

#### Scenario: WEB-PLC-04.08 -- A disabled reason is visible without hover

- GIVEN Public is selected
- AND no eligible AWS cluster matches Public
- WHEN the provider controls render
- THEN AWS SHALL be disabled
- AND the reason that AWS is unavailable SHALL be visible next to the AWS choice without hover or focus
- AND the AWS choice SHALL reference the reason as its accessible description

### Requirement: WEB-PLC-05 -- Kind Development Placement

The form SHALL expose a **Kind** option under **Local development** as a plain capability-label placement choice: the option SHALL be offered exactly when placement availability reports the `provider/kind` selector as available (a connected registered cluster advertises `provider/kind`), through the same batched availability check as any other selector (WEB-PLC-04). The form SHALL NOT key the option on a cluster name, a platform environment flag, or any other special case.

Kind SHALL be mutually exclusive with VPN and Public. Kind SHALL be selected by default only when no managed placement is available.

When Kind is the only available placement, Kind SHALL be the only placement choice rendered. The managed network and provider groups SHALL NOT be rendered in that state.

When Kind is the only available placement, the provision preview card
SHALL NOT render a default managed-placement recommendation.

Selecting Kind SHALL submit `{ placement: { selector: ["provider/kind"] } }`.

#### Scenario: WEB-PLC-05.01 -- Kind appears for Kind development

- GIVEN a connected registered cluster advertises `provider/kind`
- AND no managed placement pair is available
- WHEN the provision form renders
- THEN Kind SHALL be visible under Local development
- AND Kind SHALL be available for selection
- AND Public, VPN, Amazon Web Services, and IBM Cloud SHALL NOT be rendered
- AND the provision preview card SHALL NOT render

#### Scenario: WEB-PLC-05.02 -- Kind composes with managed placement

- GIVEN a managed placement pair is available
- AND a connected registered cluster advertises `provider/kind`
- WHEN the provision form renders
- THEN Kind SHALL remain visible under Local development
- AND managed placement choices SHALL remain available

#### Scenario: WEB-PLC-05.03 -- Kind is hidden without a provider/kind cluster

- GIVEN no connected registered cluster advertises `provider/kind`
- WHEN the provision form renders
- THEN Kind SHALL NOT be visible
- AND the form SHALL explain that no managed placement is currently available when no managed placement pair matches either

### Requirement: WEB-PLC-06 -- Form Submission Validation

The Provision gateway button SHALL remain enabled regardless of whether the form is complete, valid, or displaying validation errors. Activating the button SHALL run form validation and show field-level errors for invalid or missing values. The form SHALL NOT send a provision request until validation succeeds.

When validation fails, the form SHALL show an inline danger alert at the top of the form that summarizes the invalid fields. The alert SHALL name each invalid field with its error, and each entry SHALL be a link that moves focus to that field. The form SHALL mark each invalid field with its error text and SHALL move focus to the first invalid field in form order: gateway name, network visibility, then provider. The summary SHALL update as the user corrects fields and SHALL disappear when no field is invalid. Entered values SHALL be kept. This is the error summary and focus behavior of the platform service account dialogs (`platform-service-accounts.spec.md`, WEB-PSA-09) and of `patterns/form-section.md` and `patterns/create-flow.md`.

The gateway name is required. The form SHALL trim the name, report an empty trimmed name as the required-field error, and send the trimmed name. The gateway create endpoint that the console calls (`POST /api/hypershell/v1/gateways`) accepts any non-empty name and declares no length or character rule, so the name field SHALL show no other constraint before submit. A name that the API rejects is reported by the API failure alert of WEB-PLC-13.

#### Scenario: WEB-PLC-06.01 -- Invalid form does not submit

- GIVEN the gateway name or placement choices are invalid
- WHEN the user activates Provision gateway
- THEN the corresponding field-level errors SHALL be shown
- AND no provision request SHALL be sent

#### Scenario: WEB-PLC-06.02 -- Valid form submits

- GIVEN the gateway name and placement choices are valid
- WHEN the user activates Provision gateway
- THEN the placement-intent request SHALL be sent
- AND the button MAY show a loading state while the request is pending

#### Scenario: WEB-PLC-06.03 -- The error summary links to the invalid fields and focus moves

- GIVEN the gateway name is empty
- AND no provider is selected for the selected network
- WHEN the user activates Provision gateway
- THEN an inline danger alert SHALL list the gateway name error and the provider error, each as a link to its field
- AND focus SHALL move to the gateway name field
- AND no provision request SHALL be sent
- WHEN the user activates the provider entry in the alert
- THEN focus SHALL move to the provider choice group

#### Scenario: WEB-PLC-06.04 -- A blank name is trimmed and required

- GIVEN the user enters only spaces as the gateway name
- WHEN the user activates Provision gateway
- THEN the gateway name SHALL show the required-field error
- AND no provision request SHALL be sent

### Requirement: WEB-PLC-07 -- Backend Placement Resolution

The backend SHALL validate every required and excluded selector label using the ManagedCluster capability vocabulary. It SHALL normalize order and duplicates, reject malformed or unknown labels, and resolve a valid selector to registered clusters with connected control planes whose capability sets contain every required label and none of the excluded labels. Selector matching SHALL be literal and case-sensitive after validation; partial, wildcard, and match-any semantics SHALL NOT apply.

The `managed-cluster/` namespace is the one exception to validating a selector label against the capability vocabulary: it is a distinct selector-layer identity token (not a capability) that a platform admin uses to target one cluster by name, defined canonically in [`../platform/data-model.spec.md`](../platform/data-model.spec.md) ("Requirement: Admin ManagedCluster Identity Selector", PLAT-DATA-31) and gated by [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md) (SEC-RBAC-33). The backend SHALL recognize a `managed-cluster/<name>` token rather than reject it as an unknown label, and SHALL resolve it by name under those rules. The web-console provision form SHALL NOT submit this token: it is an `hsctl` and API path for platform admins, and the form continues to submit only capability selectors.

When one eligible cluster matches, the backend SHALL select that cluster. When multiple eligible clusters match, the backend SHALL select one at random. Each matching eligible cluster SHALL have an equal probability of selection.

The backend SHALL NOT inspect, score, or rank clusters by CPU, memory, pod usage, or other capacity data. The client SHALL neither calculate nor submit the selected cluster.

If no eligible cluster matches the selector, the backend SHALL NOT reject the create: the Gateway is LATE-BOUND. The backend SHALL create the Gateway with an empty `cluster_id`, hold it in the `Pending` phase with a clear awaiting-placement `status`, and bind it when a matching cluster appears, per [`data-model.spec.md`](../platform/data-model.spec.md) ("Requirement: Gateway Placement and Late Binding"). The backend SHALL NOT drop selector labels or fall back to another selector. This late-binding model lets a declarative `.hypershell` Gateway (which declares a selector and no `cluster_id`) import successfully even when no matching cluster is connected yet.

The backend SHALL persist BOTH the `placement` required and excluded selectors (so it can re-resolve for late binding) and, once resolved, the selected cluster identifier on the Gateway record. Gateway reconciliation SHALL use the persisted `cluster_id`. The backend SHALL re-resolve placement for an unplaced Gateway when the eligible-cluster set changes, assigning `cluster_id` as soon as a match appears.

#### Scenario: WEB-PLC-07.01 -- Backend randomly selects a matching cluster

- GIVEN two eligible AWS clusters match a public AWS intent
- WHEN the backend creates the gateway
- THEN the backend SHALL randomly select one of the two clusters
- AND the persisted Gateway record SHALL contain the selected cluster's identifier

#### Scenario: WEB-PLC-07.02 -- Backend does not use capacity

- GIVEN two eligible IBM Cloud clusters match a public IBM Cloud intent
- AND one cluster has more available capacity than the other
- WHEN the backend creates the gateway
- THEN both clusters SHALL remain eligible for random selection

#### Scenario: WEB-PLC-07.03 -- Backend re-evaluates stale availability

- GIVEN the client submits a valid placement intent
- AND the cluster available when the form rendered is no longer eligible
- WHEN the backend resolves placement
- THEN the backend SHALL select another eligible matching cluster
- OR the backend SHALL create the Gateway unplaced in the `Pending` phase, awaiting late binding

#### Scenario: WEB-PLC-07.04 -- Selector with no eligible cluster creates an unplaced Gateway

- GIVEN a valid placement selector that no connected cluster matches
- WHEN the backend creates the gateway
- THEN the Gateway SHALL be created with an empty `cluster_id` and `phase` `Pending`
- AND the create SHALL NOT return a placement-unavailable error
- AND the backend SHALL assign `cluster_id` when a matching cluster later becomes eligible

#### Scenario: WEB-PLC-07.05 -- Excluded capability removes a candidate

- GIVEN two connected clusters match `network/public` and `provider/ibm`
- AND one advertises `runtime/kata`
- WHEN the backend resolves an intent that excludes `runtime/kata`
- THEN the backend SHALL select the cluster that does not advertise `runtime/kata`

#### Scenario: WEB-PLC-07.06 -- The admin identity token is resolved, not rejected as unknown

- GIVEN a caller holding `gateway:cluster-targeting` (or `platform:admin`) submits `selector: ["managed-cluster/hyp0-mc1"]` over `hsctl` or the API
- WHEN the backend validates the selector
- THEN it SHALL NOT reject the `managed-cluster/` label as an unknown capability
- AND it SHALL resolve the cluster by name per PLAT-DATA-31, under the cluster-targeting gate (SEC-RBAC-33)

### Requirement: WEB-PLC-09 -- API and Persistence

The API contract, generated clients or adapters, authorization boundaries, and gateway provisioning tests SHALL be updated consistently for selector-based placement and batched availability. Gateway records and read APIs SHALL expose the resolved `cluster_id`. `cluster_id` SHALL be OPTIONAL (nullable) on Gateway create: a create SHALL supply EITHER an explicit `cluster_id` (pinned) OR a `placement` selector (late-bound), and SHALL accept no other placement shape. The web-console provision form submits only the selector shape; the pinned shape remains available to `hsctl apply` and the declarative `.hypershell` import.

The Gateway schema SHALL carry a persisted `placement` field. The placement selector SHALL be persisted on the Gateway record so the backend can re-resolve it for late binding after create (WEB-PLC-07). A late-bound Gateway's `cluster_id` is nullable until placement resolves.

#### Scenario: WEB-PLC-09.01 -- Existing gateway placement remains readable

- GIVEN a gateway was created through the placement-intent flow
- WHEN a gateway detail or list API is read
- THEN the response SHALL expose the resolved cluster using the existing gateway placement representation

### Requirement: WEB-PLC-10 -- Accessibility and Localization

The internal-services, provider, Kata, availability, disabled-state,
validation, Kind, recommendation, and error messages SHALL be localized.
Yes/no controls SHALL use labels that remain specific outside their visual
group context. The controls SHALL expose accessible names and selected or
disabled state through semantic PatternFly form controls. Keyboard users SHALL
be able to select and change network, provider, Kata, and Kind
placement without pointer input.

A disabled choice SHALL keep its unavailable reason in visible localized helper text and SHALL reference that text as its accessible description (WEB-PLC-04). The validation summary of WEB-PLC-06 SHALL use the alert semantics of a PatternFly inline danger `Alert`, and its links SHALL move keyboard focus to the invalid field. The skeleton placeholders of WEB-PLC-04 SHALL have a localized screen-reader label.

#### Scenario: WEB-PLC-10.01 -- Disabled provider is announced

- GIVEN VPN is selected
- AND no connected cluster matches IBM Cloud and VPN
- WHEN a keyboard or assistive-technology user inspects the provider controls
- THEN IBM Cloud SHALL be exposed as disabled
- AND the unavailable reason SHALL be shown as visible localized text next to the choice
- AND the IBM Cloud choice SHALL reference that text as its accessible description

### Requirement: WEB-PLC-12 -- Responsive Provision Layout

At the PatternFly `md` breakpoint and wider, the provision form SHALL take seven of the twelve grid columns and the provision preview card of WEB-PLC-04 SHALL take the other five, beside the form. Below the `md` breakpoint, the form and the preview card SHALL each take the full width, and the preview card SHALL stack below the form (`patterns/placement-choice.md` and `foundations/responsive-behavior.md`: stack choice cards and the recommendation panel). Disabled reasons and validation messages SHALL wrap and SHALL NOT be truncated at any width.

#### Scenario: WEB-PLC-12.01 -- The preview card stacks on a narrow screen

- GIVEN the provision form shows the preview card for an available placement
- WHEN the viewport is narrower than the PatternFly `md` breakpoint
- THEN the preview card SHALL render below the form at full width
- AND no content SHALL scroll sideways

#### Scenario: WEB-PLC-12.02 -- The preview card sits beside the form on a wide screen

- GIVEN the provision form shows the preview card for an available placement
- WHEN the viewport is at least as wide as the PatternFly `md` breakpoint
- THEN the form SHALL take seven grid columns and the preview card five grid columns, side by side

### Requirement: WEB-PLC-13 -- Provision API Failure

When the create request fails, the form SHALL stay open, keep every entered value, re-enable its fields and actions, and show an inline danger alert at the top of the form. The form SHALL choose the alert from the typed `GatewayOperationError.kind` that the adapter maps (`gateway-list-detail.spec.md`, WEB-GLIS-22, WEB-GLIS-30), never from the transport status or the error text:

| Failure | Alert |
| --- | --- |
| Kind `denied` (`403`) | A permission-limited alert. Its title SHALL say that the user doesn't have permission to provision gateways. Its body SHALL tell the user to ask an administrator for access, reusing the shared denied guidance of the gateway pages (WEB-GLIS-30, "You do not have permission to do this. Ask a platform admin for help.") rather than adding a new message. It SHALL NOT tell the user to check the values and try again. |
| Any other kind | The generic provision failure alert: the gateway was not provisioned, check the values, and try again. |

A placement-related failure SHALL also refresh placement availability (WEB-PLC-04). The alert SHALL use the alert role, and focus SHALL NOT move to it (`patterns/error-recovery.md`).

#### Scenario: WEB-PLC-13.01 -- A denied create shows the permission-limited alert

- GIVEN a user without permission to create gateways completes the provision form
- WHEN the user activates Provision gateway and the create request fails with kind `denied`
- THEN the form SHALL show an inline danger alert that says the user doesn't have permission to provision gateways and to ask an administrator for access
- AND the alert SHALL NOT suggest checking the values and trying again
- AND the entered gateway name and placement choices SHALL be kept

#### Scenario: WEB-PLC-13.02 -- Other failures keep the generic alert

- GIVEN the user completes the provision form
- WHEN the create request fails with kind `unavailable`
- THEN the form SHALL show the generic provision failure alert
- AND the entered values SHALL be kept and Provision gateway SHALL be enabled

### Requirement: WEB-PLC-14 -- Provision Verification

The production Storybook component `Production/Gateways/Create gateway` SHALL have a story for each required state of the `create-flow`, `form-section`, and `placement-choice` patterns that the provision page can reach:

- Initial, with available choices, the default selection, and the preview card;
- Availability loading, with the skeleton placeholders of WEB-PLC-04;
- Availability error (WEB-PLC-04);
- A disabled choice with its visible reason (the existing `VpnUnavailable` state);
- No managed placement, and Kind as the only placement (`LocalDevelopmentOnly`, WEB-PLC-05);
- Advanced options expanded (Kata, WEB-PLC-01);
- Validation failure, with the error summary of WEB-PLC-06;
- Submitting, with the pending Provision gateway button;
- API failure (WEB-PLC-13);
- Permission-denied API failure (WEB-PLC-13).

The Success state is the gateway detail page with the provisioning timeline (`gateway-list-detail.spec.md`, WEB-GLIS-08), which the `Production/Gateways/Gateway detail` stories cover. Recovery after partial provisioning is the gateway detail attention and timeline states of WEB-GLIS-08 and WEB-GLIS-14.

Component tests SHALL cover the skeleton placeholders, the availability error reasons, the visible disabled reasons and their accessible descriptions, the error summary and the focus move to the first invalid field, the trimmed required name, the denied and generic API failure alerts, and the stacked layout below the `md` breakpoint.

#### Scenario: WEB-PLC-14.01 -- Every provision state has a story

- GIVEN the `Production/Gateways/Create gateway` stories
- WHEN a reviewer opens them
- THEN there SHALL be a story for availability loading, availability error, validation failure, submitting, API failure, and permission-denied API failure
- AND the existing Default, LocalDevelopmentOnly, and VpnUnavailable stories SHALL remain

## Non-Goals

- Allowing users to choose both VPN and Public.
- Hard-coding support or rejection for any provider and network combination.
- Allowing users to select a concrete managed cluster from the provision form.
- User selection of the OpenShell version in the provision form.
- In-place gateway upgrades.
- Capacity-aware cluster selection or placement scoring.
- Changing existing gateway naming rules.
- Changing the resolved `cluster_id` representation on existing gateway records.
