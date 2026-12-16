import { RefObject, useEffect } from "react";

export const SEARCH_SHORTCUT = "/";

/** Whether a focused control uses the keys itself, e.g. a text input. */
export function ownsTheKeyboard(target: EventTarget | null) {
  return (
    target instanceof HTMLElement &&
    (target.isContentEditable ||
      ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName) ||
      !!target.closest('[role="dialog"], [role="listbox"], [role="menu"]'))
  );
}

/** Focuses the input on "/", unless another control owns the keyboard. */
export function useSearchShortcut(
  inputRef: RefObject<HTMLInputElement | null>
) {
  useEffect(() => {
    const focusOnShortcut = (event: KeyboardEvent) => {
      if (
        event.key !== SEARCH_SHORTCUT ||
        event.metaKey ||
        event.ctrlKey ||
        event.altKey ||
        ownsTheKeyboard(event.target)
      ) {
        return;
      }
      event.preventDefault();
      inputRef.current?.focus();
    };

    document.addEventListener("keydown", focusOnShortcut);
    return () => document.removeEventListener("keydown", focusOnShortcut);
  }, [inputRef]);
}
