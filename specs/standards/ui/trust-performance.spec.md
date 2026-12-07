# UI Trust, Performance, and Resilience Standard

**Status:** Active
**Applies to:** Data use, consent, permissions, commitments, account controls, loading, network behavior, and production monitoring

## Purpose

Protect informed user agency and make responsiveness, stability, and recovery measurable parts of interface quality.

## Requirements

### Requirement: UIS-TRST-01 -- Honest Choice Architecture

The interface SHALL NOT deceive, manipulate, obstruct, shame, disguise promotion, manufacture urgency or scarcity, repeatedly nag after a choice, or make the option benefiting HyperShell materially easier to select than its reasonable alternative.

**Verification:** Audit acquisition, consent, purchase, renewal, notification, cancellation, and deletion flows for asymmetric prominence, steps, defaults, wording, and consequences. Test user understanding before commitment.

### Requirement: UIS-TRST-02 -- Data Minimization and Transparency

Personal or sensitive data SHALL be collected only for a documented purpose and SHALL have defined use, access, sharing, retention, and deletion behavior. Material processing SHALL be explained where the user decides, not hidden only in a policy.

**Verification:** Trace each collected field and inferred attribute to the data-flow and retention record. Compare the actual implementation with point-of-decision content and test comprehension.

### Requirement: UIS-TRST-03 -- Consent and Withdrawal

Where consent is used, it SHALL be specific, informed, freely given, and unbundled as required. Optional consent SHALL NOT be preselected. Refusal and later withdrawal SHALL be as clear and practicable as acceptance.

**Verification:** Compare labels, prominence, defaults, step count, delay, and outcome for accept, refuse, review, and withdraw paths; verify the stored state and downstream effect.

### Requirement: UIS-TRST-04 -- Account and Communication Control

Users SHALL be able to find and complete cancellation, account deletion, data export, notification changes, and subscription controls without unnecessary retention friction or loss of unrelated rights.

**Verification:** Complete each path from common entry points, counting dead ends, delays, forced contact, repeated persuasion, and post-action effects. Confirm an accurate receipt.

### Requirement: UIS-TRST-05 -- Permissions, Automation, and Sensitive Exposure

Permission requests SHALL occur in context, explain benefit and refusal consequences, and recover after denial. Consequential automation SHALL be identifiable and provide correction, appeal, or human support proportional to impact. Sensitive information SHALL NOT leak through previews, notifications, URLs, shared-device persistence, or support handoffs.

**Verification:** Test allow, deny, partial, revoke, adverse automated output, appeal, lock-screen/background, logout, cache, and support-handoff states using a privacy threat model.

### Requirement: UIS-PERF-01 -- Core Web Vitals

At the 75th percentile of representative field visits, separately for mobile and desktop, traffic-bearing routes SHALL meet Largest Contentful Paint at or below 2.5 seconds, Interaction to Next Paint at or below 200 milliseconds, and Cumulative Layout Shift at or below 0.1. New or low-traffic routes SHALL use equivalent lab budgets until adequate field data exists.

**Verification:** Preserve the field query, date range, route/journey scope, percentile, device split, and sample size. Use lab tests for diagnosis, not as a substitute for field evidence when adequate field data exists.

### Requirement: UIS-PERF-02 -- Task Performance Budgets

Critical tasks SHALL have product-specific response and completion budgets for representative devices, networks, and data volumes. Tail performance and failure SHALL be visible; averages alone SHALL NOT establish a pass.

Paginated collection views SHALL request only the page needed for the current view unless an explicit bounded bulk workflow requires more. Search, filtering, and sorting that affect the collection SHALL execute at the authoritative data source for high-volume views, and their normalized state SHALL participate in request identity and reproducible navigation.

Collection views SHALL NOT issue one network request per visible item to resolve related display data. For every supported page size, cold-load request count SHALL remain within a declared bound that does not grow with the number of visible items. Related data SHALL be embedded by the authoritative API, included through a compound response, or resolved through a deduplicated bounded batch lookup (rule 3 below). Cache freshness, request deduplication, and warm-cache behavior MAY reduce subsequent traffic but SHALL NOT satisfy the cold-load request bound by themselves.

The size of every request and the amount of data a view transfers SHALL be bounded independently of the size of the fleet. A bounded request follows these rules:

1. **Fixed request size.** A request URL and its headers SHALL have a maximum size that the client code fixes and that does not grow with the number of records, identifiers, or related items. Every request URL SHALL be shorter than 2 KiB. A client SHALL NOT put an unbounded list of identifiers or other values into a query string or a header.
2. **Constant page size.** The page `size` of a request SHALL be a declared constant, or one value from a declared constant set such as the page-size options of a PatternFly `Pagination`. Each value SHALL be at most 100 and at or below the API's maximum page size. A client SHALL NOT compute a page size from the data (for example `size: ids.length`).
3. **Declared batch limit.** A batch lookup of related data SHALL deduplicate its input, SHALL declare its maximum batch size, and SHALL split larger input into consecutive batches of at most that size. The maximum batch size SHALL be at most 100, at or below the API's maximum page size, and small enough that every batch request meets rule 1. The number of batches for the largest supported page SHALL be part of the view's declared cold-load request bound. Related data that the authoritative API embeds or joins on the server SHALL be preferred over a client batch lookup.
4. **Server-computed summaries.** A summary or collection view SHALL show counts and aggregates that the server computes. It SHALL NOT fetch fan-out rows (one per gateway, sandbox, finding, member, or similar related item) to compute a count, a total, or a summary.
5. **Paginated relationships.** A one-to-many relationship that can grow with the fleet SHALL reach the client as a paginated sub-collection (`standards/platform/api-conventions.spec.md` STD-API-01), not as an array inside a resource representation. A view that shows such a relationship SHALL page, search, and sort it on the server.

A UI spec for a collection or summary view SHALL name the data source of every count and list that the view shows and the page size of every collection in the view.

Incremental server-backed search and filtering SHALL coalesce rapid input with a documented, task-appropriate debounce and cancel obsolete requests. Text typeaheads SHOULD use 250 milliseconds unless task evidence or an external contract supports a different value. A rapid input burst SHALL NOT issue one upstream request per keystroke.

**Verification:** Benchmark cold, warm, throttled, degraded, and high-volume conditions against thresholds declared before final evaluation. Record upstream request count and transferred rows for initial load, page change, search, filter, and sort; test slow typing and a rapid multi-character burst against the declared debounce; and fail an ordinary paginated view that exhausts the collection before first render or an incremental search that requests every intermediate value. Cold-render one row and the maximum supported page with distinct related identifiers; fail when related-data request count grows per row. Verify duplicate identifiers are deduplicated, batch limits are honored, and missing, partial, or failed related-data resolution preserves the primary collection with truthful unavailable states. Each collection view and each detail view SHALL have a high-volume test fixture with at least 500 related items (for example 500 gateways targeted by one policy). The test SHALL assert the cold-load request count, the rows transferred, and that the longest request URL is shorter than 2 KiB. Static analysis SHOULD reject a page `size` whose value is a `.length` expression and a template literal that builds an `in (` list from an array; a documented exception SHALL name the declared bound that keeps the request within rules 1 to 3.

#### Scenario: UIS-PERF-02.01 -- Request URL does not grow with the data

- GIVEN a view that shows related data for 500 items
- WHEN the view loads cold
- THEN every request URL SHALL be shorter than 2 KiB
- AND no query string or header SHALL carry a list of identifiers whose length depends on the number of items

#### Scenario: UIS-PERF-02.02 -- Page size is a declared constant

- GIVEN a view that resolves related records for a set of identifiers
- WHEN the view builds the request
- THEN the page `size` SHALL be a declared constant of at most 100
- AND the request SHALL NOT set `size` to the number of identifiers

#### Scenario: UIS-PERF-02.03 -- Large lookup input is split into declared batches

- GIVEN a batch lookup with a declared maximum batch size of 25 and 101 distinct identifiers, some repeated
- WHEN the lookup runs
- THEN it SHALL send 5 requests, each with at most 25 distinct identifiers and a URL shorter than 2 KiB
- AND no identifier SHALL be requested twice

#### Scenario: UIS-PERF-02.04 -- Summary counts come from the server

- GIVEN a collection view that shows "Applied on 7 of 13" for each row
- WHEN the view loads
- THEN it SHALL read the counts from server-computed fields of the row
- AND it SHALL NOT request the per-gateway rows behind the counts

#### Scenario: UIS-PERF-02.05 -- A growing relationship is paged on the server

- GIVEN a detail view of a resource related to 500 gateways
- WHEN the view shows the related gateways
- THEN it SHALL request one page of a paginated sub-collection with a declared page size
- AND search, sort, and page changes SHALL each request one new page from the server

### Requirement: UIS-PERF-03 -- Stable and Accurate Progress

The interface SHALL acknowledge action, prevent unexpected layout movement, expose accurate save/sync/progress state, and keep unrelated safe work available during long operations where feasible.

**Verification:** Measure event-to-feedback and layout shift, throttle operations, compare displayed progress with actual completion, and verify cancel/background behavior.

### Requirement: UIS-PERF-04 -- Resilient Failure and Recovery

Offline, timeout, partial failure, reconnect, retry, duplicate submission, conflict, and session-expiry behavior SHALL preserve work where feasible and explain what happened, what was committed, and what the user can safely do next.

**Verification:** Inject failures at each consequential network boundary and test reconnect, idempotency, resume, version conflict, partial completion, and support escalation.

### Requirement: UIS-PERF-05 -- Production Monitoring

Released interfaces SHALL monitor critical-task completion and failure, abandonment, support demand, accessibility regressions, performance percentiles, client errors, and harmful unintended use. Alerts SHALL have thresholds and owners.

**Verification:** Inspect production queries, segmentation, alerts, ownership, incident reviews, and evidence that findings lead to retest or design change.

## Primary Basis

- [W3C Ethical Web Principles](https://www.w3.org/TR/ethical-web-principles/)
- [W3C Privacy Principles](https://www.w3.org/TR/privacy-principles/)
- [FTC: Bringing Dark Patterns to Light](https://www.ftc.gov/reports/bringing-dark-patterns-light)
- [Core Web Vitals](https://web.dev/articles/vitals)
