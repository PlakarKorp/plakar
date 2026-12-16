import { RefObject, useEffect, useRef, useState } from "react";

const LINE_HEIGHT_PX = 16;
// Width of the edge fade, the 2rem of FADE_CLASS_NAMES.
const FADE_PX = 32;

// Literal strings, so that Tailwind finds the classes.
const FADE_CLASS_NAMES = {
  both: "[mask-image:linear-gradient(to_right,transparent,black_2rem,black_calc(100%-2rem),transparent)]",
  left: "[mask-image:linear-gradient(to_right,transparent,black_2rem)]",
  right: "[mask-image:linear-gradient(to_left,transparent,black_2rem)]",
};

/**
 * Makes a row that scrolls sideways usable with a mouse wheel, and returns
 * the class that fades the edges hiding content.
 *
 * A wheel only scrolls vertically and these rows hide their scrollbar, so a
 * mouse user has no other way to reach the items cut off. At either end, the
 * wheel goes back to scrolling the page. An item that gets focus, by a click
 * or the keyboard, scrolls clear of the fades.
 */
export function useHorizontalScroll<T extends HTMLElement>(): [
  RefObject<T | null>,
  string | undefined,
] {
  const ref = useRef<T>(null);
  const [fadeClassName, setFadeClassName] = useState<string>();

  useEffect(() => {
    const element = ref.current;
    if (!element) {
      return;
    }
    const update = () => {
      const isCutLeft = element.scrollLeft > 0;
      const isCutRight =
        element.scrollLeft + element.clientWidth < element.scrollWidth - 1;
      // A string, so an unchanged state does not render again.
      if (isCutLeft && isCutRight) {
        setFadeClassName(FADE_CLASS_NAMES.both);
      } else if (isCutLeft) {
        setFadeClassName(FADE_CLASS_NAMES.left);
      } else if (isCutRight) {
        setFadeClassName(FADE_CLASS_NAMES.right);
      } else {
        setFadeClassName(undefined);
      }
    };

    const onWheel = (event: WheelEvent) => {
      const max = element.scrollWidth - element.clientWidth;
      // A sideways trackpad swipe already scrolls the row; ctrl+wheel is a
      // pinch zoom. A vertical swipe cannot be told from a wheel, and is
      // turned sideways too.
      if (
        max <= 0 ||
        event.ctrlKey ||
        Math.abs(event.deltaX) >= Math.abs(event.deltaY)
      ) {
        return;
      }
      const unit =
        event.deltaMode === WheelEvent.DOM_DELTA_LINE
          ? LINE_HEIGHT_PX
          : event.deltaMode === WheelEvent.DOM_DELTA_PAGE
            ? element.clientWidth
            : 1;
      const delta = event.deltaY * unit;
      if (delta < 0 ? element.scrollLeft <= 0 : element.scrollLeft >= max - 1) {
        return;
      }
      event.preventDefault();
      element.scrollLeft += delta;
    };

    const revealItem = (node: EventTarget | null, isSmooth = true) => {
      let item = node instanceof Element ? node : null;
      while (item && item.parentElement !== element) {
        item = item.parentElement;
      }
      if (!item) {
        return;
      }
      // Positions in the content, not the viewport: a selection and the focus
      // that comes with it both land here, and must not add up.
      const box = item.getBoundingClientRect();
      const offset =
        box.left - element.getBoundingClientRect().left + element.scrollLeft;
      const start = offset - FADE_PX;
      const end = offset + box.width + FADE_PX - element.clientWidth;
      let left: number;
      if (start < element.scrollLeft) {
        left = start;
      } else if (end > element.scrollLeft) {
        left = end;
      } else {
        return;
      }
      const reduceMotion = window.matchMedia(
        "(prefers-reduced-motion: reduce)"
      ).matches;
      element.scrollTo({
        left,
        behavior: isSmooth && !reduceMotion ? "smooth" : "auto",
      });
    };
    // React Aria focuses a pressed item and then puts the scroll position
    // back, which would cancel a reveal started right away.
    let frame = 0;
    const revealLater = (node: EventTarget | null) => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => revealItem(node));
    };
    const onFocusIn = (event: FocusEvent) => revealLater(event.target);
    // A click on a tab does not always move focus onto it, and a selection
    // can come from the URL.
    const onSelect = (records: MutationRecord[]) =>
      records
        .filter(
          ({ target }) =>
            target instanceof Element && target.hasAttribute("data-selected")
        )
        .forEach(({ target }) => revealLater(target));

    update();
    revealItem(element.querySelector("[data-selected]"), false);
    element.addEventListener("scroll", update, { passive: true });
    // Passive listeners cannot keep the page from scrolling.
    element.addEventListener("wheel", onWheel, { passive: false });
    element.addEventListener("focusin", onFocusIn);
    const selectionObserver = new MutationObserver(onSelect);
    selectionObserver.observe(element, {
      attributeFilter: ["data-selected"],
      subtree: true,
    });
    // Labels, counts and added items change the width without any scroll.
    const resizeObserver = new ResizeObserver(update);
    const observeItems = () => {
      resizeObserver.disconnect();
      resizeObserver.observe(element);
      Array.from(element.children).forEach((child) =>
        resizeObserver.observe(child)
      );
    };
    observeItems();
    const mutationObserver = new MutationObserver(observeItems);
    mutationObserver.observe(element, { childList: true });

    return () => {
      element.removeEventListener("scroll", update);
      element.removeEventListener("wheel", onWheel);
      element.removeEventListener("focusin", onFocusIn);
      cancelAnimationFrame(frame);
      selectionObserver.disconnect();
      resizeObserver.disconnect();
      mutationObserver.disconnect();
    };
  }, []);

  return [ref, fadeClassName];
}
