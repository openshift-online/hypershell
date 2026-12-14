import { useEffect, useState, type KeyboardEvent } from "react";

import { modalMenuAppendTo } from "./modal-menu";

/**
 * The type of an option of a dialog typeahead picker (WEB-UIEX-09):
 *
 * - `selectable`: keyboard focus reaches it and Enter selects it;
 * - `unavailable`: keyboard focus reaches it, it is announced as disabled with
 *   its reason, and Enter does not select it;
 * - `status`: a loading, no results, or more results entry that keyboard focus
 *   skips.
 *
 * Unavailable and status options both render with `isAriaDisabled`, so the
 * picker passes the type: the `aria-disabled` state alone cannot tell them
 * apart.
 */
export type DialogTypeaheadOptionKind = "selectable" | "status" | "unavailable";

/** One option of a dialog typeahead picker, in display order. */
export interface DialogTypeaheadOption {
  /** Unique among the picker's options; Enter passes it to `onChoose`. */
  readonly key: string;
  /** The option type; `selectable` when omitted. */
  readonly kind?: DialogTypeaheadOptionKind;
}

interface FocusState {
  /** The focused option key, or null when no option is focused. */
  readonly key: string | null;
  /** The menu state and options the focus belongs to (see `snapshotOf`). */
  readonly snapshot: string | null;
}

/**
 * The keys that let the PatternFly `Select` close the menu. Escape is handled
 * by the hook before the modal sees it; Tab is not listed, so it moves focus
 * on. A module constant, so the `Select` keeps its key listeners between
 * renders.
 */
const selectOpenChangeKeys = ["Escape"];

/**
 * The focus belongs to one open menu with one set of options: when the menu
 * closes or the options change, no option is focused until the user presses
 * ArrowUp or ArrowDown again (WEB-UIEX-09).
 */
function snapshotOf(
  isOpen: boolean,
  options: readonly DialogTypeaheadOption[],
): string | null {
  return isOpen
    ? JSON.stringify(
        options.map((option) => [option.kind ?? "selectable", option.key]),
      )
    : null;
}

/**
 * The shared keyboard, focus, and menu placement behavior of a typeahead picker
 * in a PatternFly `Modal` (WEB-UIEX-09). The picker keeps its own PatternFly
 * `Select` typeahead (`MenuToggle` with a `TextInputGroupMain`, `SelectList`,
 * and `SelectOption`) and its own search, and spreads what this hook returns:
 *
 * - `inputProps` into the input's `inputProps`: `aria-controls`,
 *   `aria-activedescendant` for the focused option, and the key handling of the
 *   PatternFly typeahead example. DOM focus stays in the input.
 * - `listId` as the `SelectList` id, and `optionProps(index)` into each
 *   `SelectOption`, in the order of `options`.
 * - `selectProps` into the `Select`: the menu renders next to the dialog,
 *   inside the modal's focus trap (`modalMenuAppendTo`), so the modal does not
 *   hide the options from assistive technologies or clip them; Tab is left to
 *   move focus to the next control; and a pointer selection calls `onChoose`
 *   with the option value and returns focus to the input.
 *
 * Keys, with focus in the input: ArrowDown and ArrowUp open the menu, or move
 * focus through the selectable and unavailable options with a wrap at each end.
 * Enter opens the menu, or selects the focused selectable option; it never
 * submits the dialog. Escape closes an open menu without closing the modal;
 * with the menu closed it closes the modal as usual. Tab closes the menu and
 * moves focus on. Keys that end an input method composition are left to the
 * input method.
 *
 * @param inputId the id of the picker's text input
 * @param isOpen whether the menu is shown
 * @param onChoose selects the option with this key; it ignores a key that is
 *   not a selectable option
 * @param onOpenChange opens or closes the menu
 * @param options the picker's options, in display order
 */
export function useDialogTypeahead({
  inputId,
  isOpen,
  onChoose,
  onOpenChange,
  options,
}: {
  inputId: string;
  isOpen: boolean;
  onChoose: (key: string) => void;
  onOpenChange: (isOpen: boolean) => void;
  options: readonly DialogTypeaheadOption[];
}) {
  const listId = `${inputId}-options`;
  const snapshot = snapshotOf(isOpen, options);
  const [focus, setFocus] = useState<FocusState>({ key: null, snapshot });
  if (focus.snapshot !== snapshot) {
    setFocus({ key: null, snapshot });
  }
  const focusedKey = focus.snapshot === snapshot ? focus.key : null;
  const focusedIndex =
    focusedKey === null
      ? -1
      : options.findIndex((option) => option.key === focusedKey);
  const focusedOption = options[focusedIndex];
  const optionId = (index: number) => `${listId}-${String(index)}`;

  const close = () => {
    setFocus({ key: null, snapshot: null });
    onOpenChange(false);
  };

  // The modal closes on Escape from a listener on the body, and its focus trap
  // stops on Escape from a capturing listener on the document. While the menu
  // is open, the first Escape in the input closes only the menu, so it is
  // handled here, before either of them (WEB-UIEX-09).
  useEffect(() => {
    if (!isOpen) {
      return undefined;
    }
    const closeMenuOnEscape = (event: globalThis.KeyboardEvent) => {
      if (
        event.key === "Escape" &&
        !event.isComposing &&
        event.target instanceof Element &&
        event.target.id === inputId
      ) {
        event.preventDefault();
        event.stopPropagation();
        setFocus({ key: null, snapshot: null });
        onOpenChange(false);
      }
    };
    window.addEventListener("keydown", closeMenuOnEscape, true);
    return () => {
      window.removeEventListener("keydown", closeMenuOnEscape, true);
    };
  }, [inputId, isOpen, onOpenChange]);

  const move = (step: 1 | -1) => {
    const focusable = options.flatMap((option, index) =>
      option.kind === "status" ? [] : [index],
    );
    const position = focusable.indexOf(focusedIndex);
    let next: number;
    if (position === -1) {
      next = step === 1 ? 0 : focusable.length - 1;
    } else {
      next = (position + step + focusable.length) % focusable.length;
    }
    const index = focusable[next];
    setFocus({
      key: index === undefined ? null : (options[index]?.key ?? null),
      snapshot,
    });
  };

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.nativeEvent.isComposing) {
      return;
    }
    switch (event.key) {
      case "ArrowDown":
      case "ArrowUp":
        event.preventDefault();
        if (!isOpen) {
          onOpenChange(true);
        } else {
          move(event.key === "ArrowDown" ? 1 : -1);
        }
        break;
      case "Enter":
        // Enter in the picker never submits the dialog.
        event.preventDefault();
        if (!isOpen) {
          onOpenChange(true);
        } else if (
          focusedOption &&
          (focusedOption.kind ?? "selectable") === "selectable"
        ) {
          setFocus({ key: null, snapshot: null });
          onChoose(focusedOption.key);
        }
        break;
      case "Tab":
        if (isOpen) {
          close();
        }
        break;
      default:
        break;
    }
  };

  return {
    inputProps: {
      "aria-activedescendant": focusedOption
        ? optionId(focusedIndex)
        : undefined,
      "aria-controls": listId,
      onKeyDown,
    },
    listId,
    optionProps: (index: number) => ({
      id: optionId(index),
      isFocused: index === focusedIndex,
    }),
    selectProps: {
      onOpenChange: (open: boolean) => {
        if (open) {
          onOpenChange(true);
        } else {
          close();
        }
      },
      onOpenChangeKeys: selectOpenChangeKeys,
      // A selection keeps focus in the input (WEB-UIEX-09). Status options
      // have values that are not strings, or keys `onChoose` ignores.
      onSelect: (_event: unknown, value: unknown) => {
        if (typeof value === "string") {
          onChoose(value);
          document.getElementById(inputId)?.focus();
        }
      },
      popperProps: {
        appendTo: modalMenuAppendTo(inputId),
        preventOverflow: true,
      },
    },
  };
}
