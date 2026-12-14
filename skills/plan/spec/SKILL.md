---
name: spec
description: >
  Create or modify a spec following the project's spec format and conventions.
  Use when the user wants to write a new spec, add requirements or scenarios
  to an existing spec, or restructure spec content. Triggers on: "write a spec",
  "create a spec", "add a requirement", "spec this out", "define the behavior",
  "new spec for", "update the spec".
---

# Write or Modify a Spec

Help the user create or change a spec that describes desired system behavior.

Note: Specifications are not purely additive. They codify _repository intent_ and
therefore must necessarily be utterly coherent and consistent always. More concretely,
most spec additions are accompanied by deletions & modifications in other specs. To that end, be
extremely thorough to understand the entire specification landscape when executing this
workflow.

## User Input

```text
$ARGUMENTS
```

## Steps

### Phase 1 -- Frame

- **Desired state only.** Ask what the system should do, not what's broken.
- **Scope boundary.** Which components does this change touch? (API, gRPC, CP, plugins)
- **Reserved terms check.** Verify no collision with HyperShell domain terms (Gateway, ManagedCluster).
- **UI intent check.** Describe user intent, role, route, state, and accessibility semantics. Do not bind localized link or button wording to the requirement unless the exact string is itself a legal, branding, API, or accessibility contract.
- **Missing state check.** When the request or mockup leaves out a state or value (missing or unknown data, empty, loading, error, no permission), fill it from established behavior: related specs, the pattern library, existing production behavior, then PatternFly 6. Write the answer as a requirement with a scenario and cite the source. Ask only when those sources conflict or do not cover the case. See "Fill gaps from established behavior" in `skills/web-console/ui-change-flow/SKILL.md`.
- **Visual input check.** A mockup or screenshot is helpful but never required. When the user supplies one for a web-console page, capture what it shows in the spec (visible elements, states, layout intent) and reference its source. When the mockup shows a whole page, capture only the regions the request changes and leave the rest as context (see "Whole-page mockups: scope to the change" in `skills/web-console/ui-change-flow/references/visual-input.md`). For an interactive (TSX) mockup, include its mockup reference in the spec, using the format in `skills/web-console/ui-change-flow/references/visual-input.md` (Interactive mockups); point at the documented branch, not a commit. When none is supplied, write the spec from the text. This skill does not create mockups; that is a separate developer workflow (`skills/web-console/mockup-builder/`).

### Phase 2 -- Ground in the codebase

Read actual code and existing specs in the affected areas:

- Read existing specs in the target domain
- Grep the components identified in Phase 1
- Summarize back in 3-5 sentences
- Ask only where the codebase doesn't give a clear answer

### Phase 3 -- Draft the Spec

Follow the spec format:

- **Purpose section** -- one paragraph describing the domain or feature
- **Requirements** -- each states an observable behavior using RFC 2119 keywords (SHALL, MUST, SHOULD, MAY)
- **Contract clarity** -- apply the behavior and configuration rules below.
- **Scenarios** -- concrete Given/When/Then examples
- **IDs** -- a new requirement or scenario in an existing file gets the next
  free counter in that file's registered group (see "Requirement and
  Scenario IDs" below); never reuse a counter listed in the Retired IDs
  table of `specs/id-rename-map.md`. A new
  file registers its `MODULE-GROUP` in `specs/ids.md` before its first
  requirement is drafted.

### Phase 4 -- Critic Pass

Check for:

- Schema / migration impacts
- Cross-component consistency
- HyperShell terminology correctness
- Incremental API search debounce, cancellation, literal wildcard/escape semantics, and bounded request counts
- Server-state freshness, refetch, retry, and invalidation behavior rather than incidental framework defaults
- Localized caller-supplied fallback labels in reusable presentation helpers
- Every requirement and scenario heading carries an ID in the canonical
  `MODULE-GROUP-NN` / `MODULE-GROUP-NN.SS` form
- No ID is duplicated anywhere in `specs/`
- Every `MODULE-GROUP` used is present in `specs/ids.md`, and owned by this file
- No cross-reference to another spec's requirement cites a retired ID

### Phase 5 -- Apply and Verify

Apply all fixes. Place the file in `specs/{domain}/` with filename `<descriptive-title>.spec.md`.

When the Phase 1 visual input check applies, confirm the spec captures what the supplied visual shows and references its source. Do not create or require a mockup to finalize the spec.

## Spec Format Reference

### Required Format

```markdown
# <Domain> Specification

**ID prefix:** <MODULE-GROUP>

## Purpose

High-level description of this spec's domain.

## Requirements

### Requirement: <MODULE-GROUP-NN> -- <Name>

The system SHALL <observable behavior>.

#### Scenario: <MODULE-GROUP-NN.SS> -- <Name>

- GIVEN <precondition>
- WHEN <action>
- THEN <expected outcome>
- AND <additional outcome>
```

A requirement that documents a retained, deprecated, or historical behavior
may use `### Legacy compatibility: <MODULE-GROUP-NN> -- <Name>` instead of
`### Requirement:`. It still gets an ID and still numbers its scenarios the
same way.

### Behavior and Configuration Contracts

- **State the intended outcome positively.** Describe what the system does for
  each supported case. For example, write "renders the configured Kubernetes pod
  security context" rather than "does not create SCC bindings." Keep a negative
  requirement when the prohibition itself is a meaningful security boundary or
  observable contract; avoid exclusions that merely describe today's code paths.
- **Specify desired behavior independently of today's defects.** Use code to
  understand constraints and existing contracts. Put incident history and the
  reason for a change in the issue or PR description. Requirements should remain
  useful after the current bug and implementation are gone.
- **Give each setting one consistent contract.** State its exact name, accepted
  values, whether it is required, and its default when optional. A required
  setting has no default; validation reports configuration errors. An optional
  setting defines the behavior used when omitted. Keep tables, requirements,
  scenarios, and deployment examples consistent with that choice.
- **Separate the contract from rollout sequencing.** Describe deployment order
  in the issue or PR. Add a compatibility behavior only when that behavior is
  itself intended and justified; a current implementation gap does not establish
  a need for a fallback. When compatibility is required, use the transitional
  spec rules below and keep the permanent contract clear.
- **Name the subject precisely.** Distinguish the host platform, API dependency
  availability, placement capability labels, and application features. Describe
  platform-specific outcomes directly rather than defining one platform through
  features excluded from another.
- **UI copy and labels.** Keep localized labels, link text, and other cosmetic
  wording out of requirements. Name the semantic action and its destination;
  exact strings belong in the implementation and localized message catalogs.

During the critic pass, check for required settings with defaults, contradictory
omission behavior, bug-specific exclusions, and rollout workarounds presented as
permanent requirements. Rewrite these into a single intended behavior contract.

### Transitional Specs

Behavior kept only for a limited time (compatibility with older data or
clients, migration-only objects, old formats still accepted) goes in its own
file, not in the permanent spec. The full rule is STD-IDS-09 in
`specs/standards/platform/spec-identifiers.spec.md`. In short:

1. Name the file `<parent>.transitional.spec.md`, next to the parent spec.
2. Register a separate `MODULE-GROUP` prefix for it in `specs/ids.md`.
3. Use `### Legacy compatibility:` headings for its requirements.
4. Start it with a callout giving **Transitional** (why), **Remove when** (a
   checkable condition, not a date), **Check** (a query or command), and
   **On removal** (what to delete).
5. Keep the parent spec to the permanent behavior, with one short note that
   links to the transitional file.
6. Mark the transitional code with a comment naming the ID, and cite the ID
   in the tests' `Verifies:` markers.

Example: `specs/platform/openshell-gateway-keycloak.transitional.spec.md`.

When you write or change a spec, ask whether any behavior is only there for
the transition. If it is, move it to a transitional file.

### Requirement and Scenario IDs

Full syntax, stability rules, and the enforcement contract are in
`specs/standards/platform/spec-identifiers.spec.md`. Summary used while
drafting:

- **MODULE-GROUP-NN**: MODULE and GROUP are each 3-4 uppercase letters or
  digits starting with a letter; NN is a 2-digit counter (`01`-`99`, 3
  digits only past 99). Look up or register the file's `MODULE-GROUP` in
  `specs/ids.md` before assigning `NN`.
- **Scenario IDs** are `<requirement-ID>.SS`, a 2-digit counter restarting
  at `01` for each requirement.
- **Never renumber or reuse.** Reordering requirements doesn't change their
  IDs. A deleted requirement's or scenario's ID is retired: add a row to the
  Retired IDs table in `specs/id-rename-map.md` (ID, former file, replacing
  ID or `-`, reason), never a section in the spec itself. Never reassign it.
- **One file, one group**, unless the file already hosts more than one
  clearly distinct, independently-evolving sub-area -- check
  `specs/ids.md`'s "Multi-Group Files" section before assuming a second
  group is appropriate.

### Principles

1. **Desired state, not issue tracking.**
2. **Living documents.** Amended, replaced, or deleted -- never archived.
3. **Behavior contracts, not implementation plans.**
4. **Named descriptively.** `<descriptive-title>.spec.md`
5. **Every requirement and scenario has a stable ID.** Assigned once,
   carried for the life of the requirement, never reused after retirement.
   Cross-references between specs cite the ID, not a title.
