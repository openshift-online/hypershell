---
name: mockup-builder
description: >
  Interactive skill for developers to create or change a HyperShell
  web-console mockup through conversation. Builds a self-contained PatternFly 6
  Storybook mockup with mock data in specs/web-console/mockups/, shows it, and
  iterates on feedback. Use when a developer asks for a new or changed page,
  section, or flow mockup. Not part of Fullsend.
---

# Mockup builder

Turn a developer's description into an interactive Storybook mockup, then
refine it with them until they are happy.

## What a mockup is

- Design intent for a page, section, or flow. It may show future work.
- Not a spec. Production does not have to match it; the production Storybook
  shows what is built.
- Self-contained: TSX, PatternFly 6, and mock data under
  `specs/web-console/mockups/`. Never import from `components/` or `packages/`,
  and never let production code import a mockup.
- Optional input to the Fullsend UI process. Fullsend reads it through a mockup
  reference; it never builds or compares it.

## Patterns are the source of truth

Approved patterns in `specs/web-console/patterns/` define what a page includes
and how it behaves. They are requirements for the mockup, not suggestions. Do
not write mockup code until the developer approves the plan in section 3.
Depart from an approved pattern only when the developer explicitly decides to,
and record each departure in the plan and in the final summary.

## 0. Tell the developer how this works

Before anything else, when a developer asks for a mockup, reply with this
(adapt the wording, keep every point):

- You will build an interactive mockup in Storybook.
- To view it, start the mockup Storybook:

  ```bash
  cd components/web-console && pnpm run storybook:mockups
  ```

  then open <http://127.0.0.1:6007/> in a browser.
- When the mockup is finished, they can share it in either of two ways:
  - save the mockup files, commit them on a branch, and reference that branch
    in the issue (section 8); or
  - save a screenshot and attach the image file to the issue (section 9).

Then continue with section 1.

## 1. Understand the request

Ask only for what you cannot find or infer. Usually:

- the page, section, or flow, and where it lives in the app;
- the user role and the main task;
- the exact content: columns, fields, labels, actions, and their order;
- which states matter (see section 5).

Search before asking. Read:

- existing mockups in `specs/web-console/mockups/`. Extend the closest one
  instead of creating a competing variant;
- `skills/web-console/ui-change-flow/references/ui-conventions.md`;
- the owning spec, if one exists, and the production page with similar content
  (read only, for terminology and data shapes).

## 2. Select the patterns (mandatory)

1. Open `specs/web-console/patterns/index.yaml`. Do not open pattern files
   before selecting from the index.
   - Foundations: include every `load: always` entry, plus each
     `load: when-matched` entry whose `use_when` matches the request.
   - Patterns: match the request against each entry's `intent`, `use_when`,
     and `tags` (a list of items matches `collection-table` and
     `filter-toolbar`; a detail view matches `detail-page`; and so on). When
     two entries both seem to fit, follow `not_when`; its `use` field names
     the pattern that owns that situation.
2. Read every selected pattern and foundation in full. When an entry names a
   `story`, open that mockup too; it is the canonical example to follow.
3. For each matched pattern, turn its **HyperShell decision**, **Required
   states**, **Do**, and **Don't** sections into a checklist. Every item is a
   requirement for this mockup.
4. Show the developer the matched patterns and their checklist items in the
   plan (section 3). If a request conflicts with an item, say so, propose the
   pattern-fitting option, and follow the developer's decision.

If no pattern fits part of the request, say so; the mockup may propose a new
pattern, and the UI process treats it as a candidate.

## 3. Propose a plan

Before writing code, give the developer a short outline and wait for a yes or
corrections:

- page regions from top to bottom, each with the pattern that governs it;
- for each visible element: the PatternFly component or HyperShell pattern;
- the pattern checklist from section 2, and any departure the developer
  approved;
- the stories you will create, one per state, covering each pattern's
  required states;
- the mock data you will use.

## 4. Build

Files, per mockup, in `specs/web-console/mockups/<area>/`:

- `<name>.tsx`: the page component. Takes a `state` prop.
- `<name>.fixtures.ts`: mock data, one fixture per state.
- `<name>.stories.tsx`: title `Mockups/<Area>/<Page name>`, `layout:
  "fullscreen"`, one story per state.

Wrap the page in `MockupShell` or `MockupTemplate` from
`shell/mockup-template.tsx` for app chrome. Components in `common/` are
optional conveniences; use one only when it saves work and fits the design.

Follow `references/patternfly-mockup-implementation.md` (component selection
and CSS admission) and `references/mockup-conventions.md`.

Mock data:

- realistic HyperShell values: gateway names, clusters, regions, roles, users,
  dates in the product format;
- include edge cases: long names, zero, missing or unknown values, many rows;
- no lorem ipsum, no real people or real credentials.

## 5. Design checks to apply

Apply these while building, from
`skills/web-console/ui-change-flow/references/checks/`:

- **Rules and design:** PatternFly 6 components used for their documented
  purpose, tokens instead of custom CSS, no raw HTML injection.
- **Coverage:** one story per state that applies: default, empty, loading,
  error, partial or missing data, restricted (no permission), and a narrow
  screen when layout changes.
- **Usability heuristics:** visible status and progress, clear primary action,
  recovery from errors, consistent wording.
- **Content and status:** terminology, voice and tone, status vocabulary, and
  icon and color mapping from `specs/web-console/patterns/foundations/`. Write
  all visible copy to `foundations/voice-and-tone.md`.
- **Patterns:** every checklist item from section 2 is met, or is a recorded,
  developer-approved departure. Name any new pattern you propose.

Do not run an accessibility audit. Use PatternFly components as documented and
do not remove their built-in labels or semantics.

## 6. Verify, then show

Before showing the developer, walk the section 2 checklist against the
mockup item by item and fix every miss. Then run, and fix every failure:

```bash
python3 skills/web-console/ui-change-flow/scripts/check_mockup_patternfly.py <changed mockup .tsx and .css files>
make check-forbidden-dom-injection
pnpm --dir components/web-console run typecheck:mockups
```

Start the mockup Storybook in the background if it is not running:

```bash
pnpm --dir components/web-console run storybook:mockups   # http://localhost:6007
```

Capture a screenshot of each new or changed story at `1440x900` (and `390x844`
when the layout changes; see "Taking screenshots" below), open it, and fix
obvious problems before showing the developer: overlap, clipped text, wrong
component, missing state, broken layout. These self-check screenshots are
temporary; do not hand them over or keep them. Then give the developer the
story links and a one-line summary per story.

### Taking screenshots

Screenshot a story in **isolation mode**: the mockup alone, without the
Storybook sidebar, toolbar, or panels. Convert the normal story URL by taking
the story ID after `/story/` and putting it in an `iframe.html` URL:

```text
Normal:    http://localhost:6007/?path=/story/<story-id>
Isolation: http://localhost:6007/iframe.html?id=<story-id>&viewMode=story
```

For example, `?path=/story/mockups-administration-platform-policies--audit-only`
becomes
`iframe.html?id=mockups-administration-platform-policies--audit-only&viewMode=story`.
Story IDs are listed in `http://localhost:6007/index.json` (`entries` with
`type: "story"`). Give the developer normal URLs; use isolation URLs for
screenshots.

The easiest way is a browser: open the isolation URL at the target size
(`1440x900`, or `390x844` for narrow), wait until the text and data have
rendered, and capture the page. Use a browser tool if one is available.

Without a browser tool, use headless Chrome (macOS path shown; use
`google-chrome` or `chromium` on Linux):

```bash
"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new \
  --hide-scrollbars --window-size=1440,900 --virtual-time-budget=8000 \
  --screenshot=<out>.png "http://localhost:6007/iframe.html?id=<story-id>&viewMode=story"
```

or Playwright (run `pnpm --dir components/web-console exec playwright install
chromium` once if the browser is missing):

```bash
pnpm --dir components/web-console exec playwright screenshot --browser chromium \
  --viewport-size=1440,900 --wait-for-timeout=3000 \
  "http://localhost:6007/iframe.html?id=<story-id>&viewMode=story" <out>.png
```

Always wait before capturing: a screenshot taken before the web fonts load
shows no text. Open every capture and recapture with a longer wait if text is
missing. If the page is blank or shows an error, check that the mockup
Storybook is running (section 6) and that the story ID is correct.

## 7. Iterate

Apply each round of feedback, rerun section 6, and show the result again. Keep
changes to what the developer asked for. When feedback conflicts with a
pattern, say so once, offer the pattern-fitting option, and follow the
developer's decision.

## 8. Finish

When the developer is satisfied, remind them of the two ways to share the
mockup (section 0): commit the files and reference the branch (steps below), or
export a screenshot and attach it (section 9). Both can go in one issue.

1. Ask before committing. Commit only the mockup files, on a branch.
2. Print the mockup reference for the issue:

   ```markdown
   Mockup: specs/web-console/mockups/<area>/<name>.stories.tsx
   Mockup source: <owner>/<repo> branch <branch>
   ```

   Omit `Mockup source` once the mockup is on the default branch.
3. Offer to draft the GitHub issue text from the conversation: summary,
   requested change, states, the mockup reference, and a **What changed** list.
   The list names each region of the page that changes and what changes in it
   (for example, "new Connections card in the right column, below Placement").
   Developers often mock up the whole page; this list tells the Fullsend agents
   which parts to build and which are context. If the developer
   exported screenshots (section 9), remind them to attach the PNGs to the
   issue; both the images and the mockup reference can go in one issue.

## 9. Static screenshots (only when asked)

Export screenshots only when the developer asks for a screenshot or static
image of the mockup. Never export them automatically.

1. Confirm which stories (states) and sizes they want. Default: the stories
   they name at `1440x900`, plus `390x844` when the layout changes.
2. Capture them as described in "Taking screenshots", open each one, and
   recapture after fixing any rendering problem.
3. Save them outside the repository, in a folder the developer names or by
   default `~/Downloads/hypershell-mockups/<name>/`, as
   `<name>-<state>-<desktop|narrow>.png`. Never commit screenshots.
4. Give the developer the file paths. GitHub has no API for attaching images
   to an issue, so the developer drags the PNGs into the issue themselves.
   Fullsend stages attached images for its agents; the mockup reference still
   gives them every state, so suggest including both.

## References

- `references/patternfly-mockup-implementation.md`
- `references/mockup-conventions.md`
- `skills/web-console/ui-change-flow/references/ui-conventions.md`
- `skills/web-console/ui-change-flow/references/checks/`
- `specs/web-console/patterns/`
