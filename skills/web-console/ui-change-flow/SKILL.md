---
name: ui-change-flow
description: >
  End-to-end UI change process for HyperShell web-console work: classify the
  change, update the owning spec, implement, determine every applicable check,
  validate to completion, trigger human UI review when required, and publish
  Fullsend-ready PR evidence. Use for every new or changed production UI.
---

# UI change flow

This is the only entry point for HyperShell web-console UI work. Other UI
documents under this skill are references. This flow does not take or compare
screenshots against a mockup. Do not follow a separate UI-spec, visual-input, check-catalog, UI-standards,
or PatternFly workflow.

## Non-negotiable rules

- Specs, not attached issues or mockups, are the durable source of intent.
- A mockup is helpful but never required. This flow does not create mockups.
  When no mockup is attached, work from the issue text and the owning spec.
  Creating a mockup is a separate developer workflow
  (`skills/web-console/mockup-builder/`).
- Classify risk as Tier 0, Tier 1, or Tier 2. Use the Tier 0 copy-only fast
  path only when every eligibility condition in this flow is met; otherwise do
  not use the tier to narrow validation. A check may be omitted only when it
  cannot apply to the changed UI.
- Run implementation → validation → fix until every applicable check passes or
  a real blocker is documented. A failed check is implementation work.
- Fullsend owns all `agent/*` labels. Emit a structured result; never add or
  remove a lifecycle label directly.
- Human UI review, when triggered, blocks automatic merge eligibility but does
  not stop automated code review.

## 1. Intake and classify

1. Read the work item and identify every input: text description, screenshot,
   static mockup, interactive mockup, existing UI, or a combination. Record where
   each input came from. Inputs usually remain attached to the Jira or GitHub item.
   For a static image input, open and inspect the image in an image-capable
   runtime. If the runtime cannot inspect the image, record that capability
   limit and ask for a text inventory of the visible elements; do not
   guess the visible elements or PatternFly mapping from the filename alone.
   For an interactive (TSX) mockup, find it from the mockup reference in the
   work item or spec and read it as described in `references/visual-input.md`
   (Interactive mockups), including when it is on another branch or fork.
   When a mockup shows a whole page, the work item text defines what changes:
   find the changed regions and treat the rest as context, as described in
   `references/visual-input.md` (Whole-page mockups: scope to the change).
   Report other differences; do not implement them.
2. Inspect the affected production component, owning spec, positive pattern
   library, and relevant shared UI package before choosing a tier.
3. Establish the specification baseline:
   - The **baseline spec** describes the UI before this work.
   - The **target spec** is the self-contained, reconciled owning spec after
     this work's requested behavior is written into it.
   - The **implemented result** is the final code, tests, and visual output.
4. Classify by comparing the implemented result with the target spec, not with
   the baseline spec:
   - **Tier 0: exact match.** The implemented result exactly matches the target
     spec and established pattern; only localized copy, tokens, props, or
     fixtures change.
   - **Tier 1: normalized implementation.** The implemented result exactly
     matches a clear, internally consistent target spec and uses only existing
     approved patterns, components, terminology, and interaction conventions.
     A small, consistent, bounded change across two pages can be Tier 1 when
     it requires no new pattern or design judgment.
   - **Tier 2: structural or divergence risk.** The implemented result is
     ambiguous, diverges from the target spec, creates page-specific divergence,
     changes navigation, materially changes layout, responsive behavior, or
     accessibility semantics, introduces a new or materially changed shared
     component or pattern, or has unresolved conflicts among specs, patterns, or
     visual inputs.
5. Record the tier and a one-to-three sentence rationale. If classification is
   uncertain, choose the higher tier and say why.

### Classification examples

| Tier | Example |
|---|---|
| Tier 0 | Change a localized button label or message ID without changing semantics, component, state, layout, or accessibility. |
| Tier 1 | Hide gateway Rename and Delete menu actions on the list and detail pages based on `can_edit` and `can_delete`, after the owning spec fully describes both pages, permission states, and removal from keyboard and screen-reader access. |
| Tier 2 | Introduce an "all buttons are purple" visual convention or another new reusable pattern that future work will depend on. |
| Tier 2 | Change navigation, create a page, materially alter responsive behavior, or leave conflicting requirements unresolved. |
| Tier 2 | Implement a component according to PatternFly or accessibility guidance when the requested visual or interaction conflicts with that guidance; the result differs from the provided mockup and needs human review of the intentional deviation. |

The number of affected pages is not a tier by itself. Scale, consistency,
shared surface area, and unresolved design or specification ambiguity determine
the tier.

Tier 1 is the normal tier for a clear UI change that is fully described by a
reconciled target spec and uses established patterns. Do not promote it to
Tier 2 merely because production UI, tests, Storybook coverage, or the target
spec changed, because multiple pages receive the same bounded change, or
because a mockup was not supplied when the behavior leaves no design judgment
to make.

### Tier 0 copy-only fast path

Use this fast path only when all of the following are true:

- The production component, route, props, state, data flow, layout, navigation,
  and accessibility semantics are unchanged.
- The only production change is localized text or a message ID used by an
  existing approved PatternFly component.
- The component still uses the same existing HyperShell or approved
  PatternFly component.
- Any repository mockup change only updates the same visible text.

If any condition is uncertain, use the normal Tier 0 process rather than the
fast path. The fast path does not apply to new or changed components, routes,
layouts, interactions, states, props, fixtures, tokens, visual hierarchy,
accessibility semantics, shared packages, or non-localized user-visible copy.

Required evidence: tier, rationale, input inventory, affected surfaces, and
whether each input is text, static, interactive, or an existing UI.

## 2. Create or update the spec

1. Locate the owning spec. Do not rely on the issue, Jira item, or mockup as the
   permanent behavioral description.
2. Make the tier-based spec decision. Before implementation, reconcile every
   applicable owning feature spec, pattern rule, accessibility requirement,
   and visual input into the target spec:
   - Tier 0 normally makes no spec change. If requested behavior is observable
     and not represented, update the spec anyway.
   - Tier 1 updates acceptance criteria or state coverage when the existing spec
     does not describe the requested behavior.
   - Tier 2 creates or updates the owning spec before implementation.
3. Make the spec self-contained: required behavior, structure, states,
   terminology, constraints, and observable outcomes. Do not make the spec depend
   on reading a linked issue or attachment.
4. Treat an attached mockup or screenshot as intent: capture what its changed
   regions show in the spec and reference its source. Do not restate unchanged
   parts of a whole-page mockup. For an interactive mockup, copy its
   mockup reference into the spec. Do not create a repository mockup. When
   the work item has no mockup, write the spec from the issue text; ask for
   clarification only when the text leaves a required behavior or layout
   decision open.
5. State the data source of every count and list the view shows (a
   server-computed field, or a paginated endpoint) and the page size of every
   collection (UIS-PERF-02). A relationship that grows with the fleet is a
   server-paged sub-collection, and a count is a server-computed field, never a
   client tally of fetched rows (UIS-PERF-02 rules 4-5, STD-API-01, STD-API-03).

### Fill gaps from established behavior

Work items and mockups often leave out a state or value: missing or unknown
data, empty, loading, error, partial failure, or no permission. Before asking a
human or blocking, resolve the gap from these sources, in order:

1. the owning spec and related specs;
2. the HyperShell pattern library (`specs/web-console/patterns/`), especially
   `foundations/content-and-data.md`, `foundations/state-coverage.md`,
   `foundations/status-vocabulary.md`, `foundations/voice-and-tone.md`, and
   patterns such as `empty-state`, `error-recovery`, `metric-unavailable`,
   `inline-status`, and `permission-gate`;
3. how production code already handles the same kind of value or state;
4. PatternFly 6 guidance.

When these sources give one consistent answer, adopt it: write it into the
spec as a requirement with a scenario, cite the source, and continue. Behavior
taken from an established source is prescribed, not a design judgment. By
itself it does not require human input, human review, or Tier 2, and it is not
a reason to block or reject the work.

Request human input only when the sources conflict, none of them covers the
case, or the choice changes what the user can do.

Example: a status the API may omit is shown as an explicit `Unknown` with the
gray unknown status treatment, never as an empty value or as healthy
(`content-and-data.md`, `status-vocabulary.md`).

An agent-written target spec can be authoritative only when the work item
clearly prescribes the behavior, all conflicting existing requirements are
reconciled, no visual or interaction design judgment is required, and relevant
states are fully specified, after filling gaps from established behavior. If
any of those conditions is still false, request human input or classify the
change Tier 2.

Accessibility is a non-negotiable baseline. If a work item, mockup, or target
spec would omit required error identification, keyboard access, semantics,
contrast, or another accessibility obligation, implement the minimum compliant
behavior, update the target spec to record it, and document the intentional
deviation from the conflicting input. Such a deviation requires Tier 2 and human
review; the agent must not ship a known inaccessible result to match a mockup.

Use the usability severity ladder:

- **Blocking:** the user cannot complete the task, safely recover, understand
  the result, or avoid accidental data loss or a destructive effect. Implement
  the minimum correction immediately using the closest approved pattern, update
  the target spec, record the heuristic ID and deviation from any conflicting
  input, and classify the work Tier 2.
- **Major:** a documented usability heuristic clearly fails and an approved
  pattern supplies an unambiguous correction. Implement the minimum correction,
  update the target spec, record the heuristic ID and deviation, and classify
  the work Tier 2.
- **Minor or preference-based:** wording, placement, hierarchy, density, or
  workflow taste could reasonably vary. Do not redesign the requested UI.
  Preserve the requested design and report the finding and options for human
  review.

The agent may choose a usability correction only when the failing heuristic,
user task, required correction, and chosen approved pattern are concrete. If
more than one plausible correction exists, request human input instead of
inventing a redesign.

Required evidence: owning spec path, decision made, and, when supplied, the
source visual reference and any existing repository mockup story used.

## 3. Implement

1. Implement only against the target spec and the applicable HyperShell and
   PatternFly references in this skill.
2. Follow component-selection order exactly:
   1. Existing HyperShell component or approved positive pattern.
   2. PatternFly 6 component or documented pattern.
   3. Composition of PatternFly primitives.
   4. New shared component only after a documented search proves a genuine gap.
3. Keep live data, routing, session, API, and infrastructure effects outside the
   presentation view.
4. If implementation reveals missing behavior, return to the spec decision before
   continuing. Do not silently expand scope.

Required evidence: selected component or pattern, reuse rationale, spec
conformance, and any intentional deviation with authority to make it.

## 4. Determine every applicable check

For a Tier 0 copy-only change, use the precomputed applicability matrix below.
Read an individual check reference only when a matrix entry is unclear or the
change fails an eligibility condition. For every other UI change, read all
check files in `references/checks/`. Build a written applicability table; do
not copy their requirements into the PR. For each check, record `applies`,
`does not apply`, or `blocked`, plus evidence.

| Check | Reference | Always consider |
|---|---|---|
| Rules and design | `references/checks/rules-and-design.md` | Component choice, tokens, presentation boundary, forbidden DOM injection, deviations |
| Coverage | `references/checks/coverage.md` | Happy, empty, loading, error, unauthorized, role, modes, responsive, Storybook |
| Accessibility | `references/checks/accessibility.md` | Keyboard, focus, semantics, contrast, non-color status, screen reader |
| Usability heuristics | `references/checks/usability-heuristics.md` | Progress, forms, validation timing, dynamic behavior, findability |
| Conformance and automation | `references/checks/conformance.md` | Spec, work item, tests, build, lint, type, Storybook, command evidence |
| Visual input | `references/checks/visual-input.md` | Input normalization, deviations, transient artifacts, mockup reuse |
| New pattern | `references/checks/new-pattern-determination.md` | Reuse search, candidate contract, library admission, human review |

Tier 0 copy-only applicability matrix:

| Check | Applicability | Required evidence |
|---|---|---|
| Rules and design | Applies | Confirm the component and PatternFly usage are unchanged and the text remains in the localized message model. |
| Coverage | Applies | Run the focused tests for the affected component or feature and confirm existing states are unchanged. |
| Accessibility | Applies | Inspect the rendered element or its test to confirm label text, semantics, keyboard operability, focus behavior, and target are unchanged. |
| Usability heuristics | Applies | Confirm the new text is clear, accurate, and does not change an action or state meaning. |
| Conformance and automation | Applies | Run i18n extraction/check, the focused component test, the forbidden DOM-injection scan, and the affected package gate required by repository policy. |
| Visual input | Applies only when a repository mockup changes | Update the same text in the existing mockup and run its focused test or typecheck. |
| New pattern | Does not apply | The existing component and pattern remain unchanged. |

A Tier 0 change that is not copy-only still receives applicable accessibility,
design, coverage, conformance, and usability checks. For example, link text,
semantics, keyboard operability, focus, target, and surrounding state must be
checked.

Required evidence: the applicability table and the reason each omitted check
cannot apply to this change.

## 5. Propose a new pattern only after proving a gap

1. Search `specs/web-console/patterns/index.yaml`, relevant foundations and
   patterns, HyperShell production components, shared UI packages, Storybook
   stories, and applicable PatternFly 6 documentation.
2. Record each searched component or pattern and why it cannot meet the required
   behavior, accessibility, states, or data contract.
3. Extend the closest existing pattern when it already owns the user intent.
4. Only after a genuine gap remains, add a candidate pattern document, update
   `index.yaml`, and add a deterministic canonical Storybook example.
5. Define API, states, accessibility, responsive behavior, terminology, and
   integration boundaries.
6. Run:

   ```bash
   python3 skills/web-console/ui-change-flow/scripts/check_ui_pattern_library.py
   ```

Creating or materially changing a shared pattern changes the work to Tier 2 and
requires human UI review. A pattern remains `candidate` until human review
approves its contract and canonical example. Future work may rely on the pattern
only after that approval; do not treat a newly written candidate pattern as an
established approved pattern.

Required evidence: search inventory, rejection reasons, pattern document,
index entry, story, checker result, and human-review trigger.

## 6. Validate to completion

1. Run every applicable check from the applicability table.
2. If any check fails or inspection finds a defect, stop the completion path,
   return to implementation, fix it, and rerun the checks affected by the fix.
3. Repeat until all applicable checks pass or a genuine external blocker is
   documented. An unimplemented state or known mismatch is not a blocker.
4. Use the command matrix in `references/checks/conformance.md`. At minimum,
   browser UI changes require:

   ```bash
   make check-forbidden-dom-injection
   ```

5. Run the broader repository checks required by the changed packages. Do not
   replace type, lint, unit, build, or Storybook checks with a visual review.
   For a Tier 0 copy-only change, run the affected package gate and repository
   policy checks; do not run unrelated frontend package gates.
6. Do not commit generated screenshots or HAR files. Store task-local evidence
   outside the PR.

Required evidence: command or inspection, result, failures found, fixes made,
rerun result, and any documented blocker.

## 7. Determine human UI review

Set `human_review_required: true` when any trigger applies:

- The final built item differs from the target spec, the work item, or the
  changed regions of the visual input. Differences outside the changed regions
  are reported, not reviewed.
- The change introduces structural or pattern risk, including Tier 2 work.
- No visual input was provided and the agent had to make a visual or interaction
  design decision that the target spec does not fully prescribe. Behavior
  taken from an established source (see "Fill gaps from established behavior")
  is prescribed and is not this trigger.
- The agent made a discretionary specification, requirement, status-model,
  interaction, or shared-component contract decision that the work item and
  reconciled target spec did not already prescribe. Updating the target spec to
  reflect prescribed requested behavior does not trigger human review by itself.
- Accessibility or usability risk could not be resolved automatically.
- A new pattern was proposed or created.

For each trigger, explain what decision was made, why it needs human judgment,
and what the human should verify. If no trigger applies, explicitly record that
decision and the reason.

When a trigger applies, the completed code-implementation result includes all
three human-review fields:

```json
{
  "human_review_required": true,
  "human_review_reason": "Tier 2 layout change: the access table moved into a tab.",
  "human_review_checklist": {
    "app": [
      {
        "path": "Gateways > a gateway > User access",
        "verify": "The access table opens in the User access tab and keeps the Grant access button above it"
      }
    ],
    "storybook": [
      {
        "story_path": "Production > Gateways > User access",
        "story_name": "Empty",
        "verify": "The empty state names the gateway and offers Grant access"
      }
    ]
  }
}
```

Fill the checklist for the human reviewer:

- Add one item for each thing that needs human judgment, on every changed page
  and every new or changed story the trigger covers.
- `path` is the real navigation path in the running app, using the same clicks
  as the "How to view this change" comment. For a dialog or other element with
  no route, include the clicks that open it, for example
  `Gateways > a gateway > User access > Grant access`.
- `story_path` and `story_name` are the real Storybook sidebar title path and
  story name.
- `verify` states what to check and what the reviewer should see, for example
  "The Region column shows Not applicable for gateways without a region". Do not
  just name the page or story.
- Each value is a single line. Placeholders such as `<page>`, `TBD`, `TODO`,
  `FIXME`, and generic actions such as "Review the UI" fail validation and stop
  the transition.
- Leave out a section that has no items, but include at least one item.

Do not write the heading, start commands, or the label-removal step: Fullsend
adds them.

Fullsend validates the checklist, then posts it on the linked PR as a separate
`Human UI review checklist` comment, before any label changes. It adds
`agent/reviewable-code` and `agent/human-review-required` together in one issue
label-add request, then adds the human-review gate and the same review
explanation to the linked PR. A rerun updates the same checklist comment. Automated code review continues. Mergify
cannot merge the PR while it has `agent/human-review-required`; after human
review, a person manually removes that label from both the issue and PR.
Non-UI PRs are not blocked by the absence of UI review labels.

## 8. Publish PR evidence

The PR description must contain an implementation record with:

- UI tier and rationale.
- Input inventory and spec reference.
- Component or pattern reuse decision.
- New-pattern search evidence and proposed contract, if applicable.
- Storybook and state coverage.
- Applicability table and omitted-check reasons.
- Commands and inspections run, with pass/fail results and fix loops.
- Design and accessibility conclusions.
- Intentional deviations and their authority.
- Human-review trigger and verification request, or an explicit no-trigger reason.
- Build-gate terminal state when applicable.

Do not report UI work as complete while evidence is missing, a check is pending,
or a known visual mismatch remains.

### Post a "How to view this change" PR comment

After pushing, post one comment on the PR that tells a reviewer how to see the
change two ways: in the running console and in the production Storybook. Fill
in the real navigation path and the real story titles and story names for this
change; do not leave placeholders. List every changed page and every new or
changed story.

Use this template:

```markdown
## How to view this change

### In the browser

1. Start the API: `cd components/api-server && make run-no-auth`
2. In another terminal, from the repository root: `pnpm dev`
3. Open http://127.0.0.1:5173 and go to **<navigation path, for example
   Gateways>**. <What to look for, for example "the new Region column in the
   gateway table">.

### In the production Storybook

1. Start Storybook: `cd components/web-console && pnpm run storybook`
2. Open http://127.0.0.1:6006
3. In the sidebar, open **<story title path, for example Production >
   Gateways > Gateway list>** and select **<story names, for example Default,
   Empty>**.
```

Rules:

- The first line is the heading `## How to view this change`. When a comment
  that starts with that heading already exists on the PR (a later run of this
  phase), edit it instead of posting another.
- For a Tier 0 copy-only change, still post the comment; name the page and the
  story where the new text appears.
- When the change has no route of its own (for example a dialog or a shared
  component), give the clicks that open it from a page.
- In a dry run, print the comment instead of posting it.

## 9. Emit the Fullsend result

When implementation and PR evidence are complete, emit the code-implementation
structured result using `.fullsend/schemas/code-implementation-result.schema.json`.
For a completed result, include `schema_version`, `phase`, `outcome`,
`rationale`, `pr_number`, `head_sha`, and, when triggered, the three human-review
fields above. Use `blocked` only for a hard external prerequisite failure, not
for unfinished implementation or validation.

Example completed human-review result:

```json
{
  "schema_version": "1",
  "phase": "code-implementation",
  "outcome": "completed",
  "rationale": "Implemented the reconciled Tier 2 target spec and completed all applicable checks.",
  "pr_number": 123,
  "head_sha": "0123456",
  "human_review_required": true,
  "human_review_reason": "Tier 2 layout change; verify the final navigation and empty/error states.",
  "human_review_checklist": {
    "app": [
      {
        "path": "Gateways > a gateway > User access",
        "verify": "The User access tab shows the access table, and an error loading it shows the inline danger alert with Retry"
      }
    ],
    "storybook": [
      {
        "story_path": "Production > Gateways > User access",
        "story_name": "Empty",
        "verify": "The empty state names the gateway and offers Grant access"
      }
    ]
  }
}
```

Fullsend maps the result to the lifecycle:

| UI step | Fullsend phase |
|---|---|
| Intake and classification | Triage, then spec implementation setup |
| Spec decision and update | Spec implementation |
| Spec approval | Spec review |
| Implementation, checks, validation, and human-review decision | Code implementation |
| Parallel human UI review and automated code review | Code implementation and code review |
| PR evidence and merge eligibility | Code-implementation handoff and code review |

## References

- `references/ui-conventions.md`
- `references/ui-standards.md`
- `references/visual-input.md`
- `references/patternfly.md`
- `references/checks/`
- `specs/web-console/patterns/`
