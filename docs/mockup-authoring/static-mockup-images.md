# Static mockup images

> Staging material for the upcoming mockup-authoring skills. This is not part
> of the UI change flow or any Fullsend agent process. Moved from
> `skills/web-console/ui-change-flow/references/visual-input.md and skills/web-console/ui-change-flow/references/checks/visual-input.md`.

## From references/visual-input.md

### Creating a static mockup image

Use this workflow when an agent must compose a new static visual mockup rather
than capture an existing rendered UI. The image is exploratory design input,
not a production implementation contract.

Before generating the image, prepare a visual brief containing:

- purpose, user role, route or screen name, and primary task;
- the exact visible text, including title, labels, buttons, statuses, and help
  text;
- state, sample data, permissions, and empty or unavailable values;
- page regions and hierarchy from top to bottom;
- component reuse map using HyperShell and PatternFly 6 components;
- layout, grid, spacing density, alignment, and primary action placement;
- responsive target, normally desktop `1440x900`; request a second narrow
  `390x844` image when stacking changes the design;
- semantic colors, status icons, typography, focus target, and locale;
- intentional deviations from the pattern library.

When generating the bitmap, use the repository `imagegen` skill and prompt for
a clean, flat, high-contrast PatternFly 6 web-console mockup. Require exact
text, realistic UI density, accessible contrast, and no decorative imagery,
brand ambiguity, photorealism, placeholders such as lorem ipsum, or invented
controls.

After generation:

1. Inspect the image against the visual brief and the selected patterns.
2. Correct text, hierarchy, component choice, status treatment, or layout drift
   before sharing it.
3. Return the image with the complete screenshot capture contract and the
   visual brief.
4. Label the result `AI-generated static mockup - exploratory`.
5. Do not commit the bitmap or treat it as authoritative. Before production
   implementation, normalize it into a written spec and, for Tier 2 work, an
   interactive repository mockup.

If the user wants deterministic, reviewable UI instead of an exploratory image,
create or extend the interactive Storybook mockup rather than generating a
bitmap.

## From references/checks/visual-input.md

### Static AI mockup workflow

Use this workflow only when an agent must compose a new exploratory static
mockup and deterministic Storybook output is not the requested deliverable. A
static bitmap is exploratory input, not a production implementation contract.

Before generating the image, prepare a visual brief containing:

- purpose, user role, route or screen name, and primary task;
- exact visible text, including title, labels, buttons, statuses, and help text;
- state, sample data, permissions, and empty or unavailable values;
- page regions and hierarchy from top to bottom;
- component reuse map using HyperShell and PatternFly 6 components;
- layout, grid, spacing density, alignment, and primary action placement;
- responsive target, normally desktop `1440x900`; request a second narrow
  `390x844` image when stacking changes the design;
- semantic colors, status icons, typography, focus target, and locale;
- intentional deviations from the pattern library.

When generating the bitmap, use the repository `imagegen` skill and require:

- clean, flat, high-contrast PatternFly 6 web-console styling;
- exact text and realistic UI density;
- accessible contrast;
- no decorative imagery, brand ambiguity, photorealism, lorem ipsum, or invented
  controls.

After generation:

1. Inspect the image against the visual brief and selected patterns.
2. Correct text, hierarchy, component choice, status treatment, or layout drift
   before sharing it.
3. Return the image with the screenshot capture contract and visual brief.
4. Label the result `AI-generated static mockup - exploratory`.
5. Do not commit the bitmap or treat it as authoritative.

If the user wants deterministic, reviewable UI, create or extend an interactive
Storybook mockup rather than generating a bitmap.

#### VI-011 - Static mockup inspection

- **Applies to:** every AI-generated or externally supplied static mockup.
- **Check:** inspect the image against the visual brief, selected patterns,
  terminology, status mapping, hierarchy, and responsive target before sharing
  or implementing from it.
- **Evidence:** inspection result and corrections made.
- **Fail when:** a generated image is shared without inspection or contains text,
  hierarchy, status, component, or layout drift.
