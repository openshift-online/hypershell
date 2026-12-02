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

## 1. Understand the request

Ask only for what you cannot find or infer. Usually:

- the page, section, or flow, and where it lives in the app;
- the user role and the main task;
- the exact content: columns, fields, labels, actions, and their order;
- which states matter (see section 4).

Search before asking. Read:

- existing mockups in `specs/web-console/mockups/`. Extend the closest one
  instead of creating a competing variant;
- `specs/web-console/patterns/index.yaml` and every pattern or foundation it
  points to that fits the request;
- `skills/web-console/ui-change-flow/references/ui-conventions.md`;
- the owning spec, if one exists, and the production page with similar content
  (read only, for terminology and data shapes).

## 2. Propose a plan

Before writing code, give the developer a short outline and wait for a yes or
corrections:

- page regions from top to bottom;
- for each visible element: the PatternFly component or HyperShell pattern;
- the stories you will create, one per state;
- the mock data you will use.

Point out where the request conflicts with a pattern or PatternFly guidance,
and propose the pattern-fitting option. If no pattern fits, say so; the mockup
may propose a new one, and the UI process will treat it as a candidate.

## 3. Build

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

## 4. Design checks to apply

Apply these while building, from
`skills/web-console/ui-change-flow/references/checks/`:

- **Rules and design:** PatternFly 6 components used for their documented
  purpose, tokens instead of custom CSS, no raw HTML injection.
- **Coverage:** one story per state that applies: default, empty, loading,
  error, partial or missing data, restricted (no permission), and a narrow
  screen when layout changes.
- **Usability heuristics:** visible status and progress, clear primary action,
  recovery from errors, consistent wording.
- **Content and status:** terminology, status vocabulary, and icon and color
  mapping from `specs/web-console/patterns/foundations/`.
- **Patterns:** reuse existing patterns first; name any new one you propose.

Do not run an accessibility audit. Use PatternFly components as documented and
do not remove their built-in labels or semantics.

## 5. Verify, then show

Run, and fix every failure:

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

Find story IDs in `http://localhost:6007/index.json` (`entries`, `type:
"story"`). Render one story with its iframe URL:
`http://localhost:6007/iframe.html?id=<story-id>&viewMode=story`.

Use headless Chrome when it is installed (macOS path shown; use
`google-chrome` or `chromium` on Linux):

```bash
"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new \
  --hide-scrollbars --window-size=1440,900 --virtual-time-budget=8000 \
  --screenshot=<out>.png "http://localhost:6007/iframe.html?id=<story-id>&viewMode=story"
```

Otherwise use Playwright (run `pnpm --dir components/web-console exec
playwright install chromium` once if the browser is missing):

```bash
pnpm --dir components/web-console exec playwright screenshot --browser chromium \
  --viewport-size=1440,900 --wait-for-timeout=3000 \
  "http://localhost:6007/iframe.html?id=<story-id>&viewMode=story" <out>.png
```

Always wait before capturing: a screenshot taken before the web fonts load
shows no text. Open every capture and recapture with a longer wait if text is
missing.

## 6. Iterate

Apply each round of feedback, rerun section 5, and show the result again. Keep
changes to what the developer asked for. When feedback conflicts with a
pattern, say so once, offer the pattern-fitting option, and follow the
developer's decision.

## 7. Finish

When the developer is satisfied:

1. Ask before committing. Commit only the mockup files, on a branch.
2. Print the mockup reference for the issue:

   ```markdown
   Mockup: specs/web-console/mockups/<area>/<name>.stories.tsx
   Mockup source: <owner>/<repo> branch <branch>
   ```

   Omit `Mockup source` once the mockup is on the default branch.
3. Offer to draft the GitHub issue text from the conversation: summary,
   requested change, states, and the mockup reference. If the developer
   exported screenshots (section 8), remind them to attach the PNGs to the
   issue; both the images and the mockup reference can go in one issue.

## 8. Static screenshots (only when asked)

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
