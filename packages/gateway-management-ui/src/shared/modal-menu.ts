/**
 * Where a select or typeahead menu inside a PatternFly `Modal` renders
 * (`popperProps.appendTo`).
 *
 * The default, the document body, does not work in a modal: while the modal
 * is open it sets `aria-hidden` on every other child of the body each time it
 * renders, so screen readers cannot reach a menu there. Rendering the menu
 * inline does not work either: the modal box scrolls its content, so the menu
 * is clipped at the dialog's edge.
 *
 * The menu renders next to the dialog instead, in the modal's focus trap: the
 * modal does not hide it, it is not clipped, and focus may move into it.
 *
 * @param anchorId the id of an element inside the dialog, such as the input
 *   of the menu's toggle
 */
export function modalMenuAppendTo(anchorId: string) {
  return (): HTMLElement =>
    document.getElementById(anchorId)?.closest<HTMLElement>('[role="dialog"]')
      ?.parentElement ?? document.body;
}
