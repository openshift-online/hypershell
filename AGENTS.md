# HyperShell agent rules

## Mandatory UI change flow

For every new or changed HyperShell web-console UI, read and execute
`skills/web-console/ui-change-flow/SKILL.md`. Classify the change, make the
spec decision, determine every applicable check, and validate to completion
before reporting the UI work.

Mockups are helpful, optional inputs and never required deliverables. Do not
create a repository mockup unless the task explicitly asks for one. When asked to
create or change a mockup, read and execute
`skills/web-console/mockup-builder/SKILL.md` before writing mockup code; its
pattern step is mandatory.
A mockup is design intent, not a spec; production is never compared against it
by screenshot.
Human UI review, when triggered by the canonical flow, blocks automatic merge
eligibility but not automated code review.

## Repository conventions

Read `CLAUDE.md` before implementation and follow its repository commands and
critical conventions.

## Forbidden browser DOM injection

Never use React's raw-HTML prop, DOM HTML properties or methods, or equivalent
HTML-injection helpers in browser source, Storybook stories, or mockups. Render
React elements or use an approved parser that returns React elements. Run
`make check-forbidden-dom-injection` before handing off browser UI changes.
