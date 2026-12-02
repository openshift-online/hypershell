# Mockup authoring (staging)

This folder holds guidance for creating web-console mockups. It is raw material
for separate developer skills that are still to be built.

Mockups are helpful but never required. The UI change flow
(`skills/web-console/ui-change-flow/`) and the Fullsend agents never create a
mockup. They use one only when it already exists or is attached to the work
item; otherwise they work from the issue text and the owning spec.

Contents:

- `patternfly-mockup-implementation.md` - build mockups from PatternFly 6 and
  existing HyperShell components.
- `static-mockup-images.md` - compose an exploratory static mockup image.
- `mockup-conventions.md` - conventions specific to the mockup workspace.

Related, but kept with the process because the UI build gate uses it to compare
an existing mockup with production:

- `skills/web-console/ui-change-flow/references/mockup-story-structure.md`
- `skills/web-console/ui-change-flow/scripts/check_mockup_patternfly.py`
