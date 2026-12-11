import { getLocalStorage, setLocalStorage } from "@plakar-ui/common/utils";
import { RefObject, useEffect, useRef, useState } from "react";
import { z } from "zod";

const STORAGE_KEY = "plakar_assistant_window";

export const NESTOR_SIZE = 104;

const MARGIN = 8;
export const MIN_WIDTH = 400;
export const MIN_HEIGHT = 340;
// Below this width of the screen, the chat is a fixed panel.
const SMALL_SCREEN = 1024;
// Below this width of the screen, a docked chat folds the sidebar.
const FOLDED_SIDEBAR_SCREEN = 1600;
// What the pages need to stay readable.
const PAGE_MIN_WIDTH = 700;

const BoxSchema = z.object({
  x: z.number(),
  y: z.number(),
  w: z.number(),
  h: z.number(),
});

const SavedWindowSchema = z.object({
  isDocked: z.boolean(),
  dockedWidth: z.number(),
  box: BoxSchema.optional(),
});

export type Box = z.infer<typeof BoxSchema>;
type SavedWindow = z.infer<typeof SavedWindowSchema>;
type Size = { w: number; h: number };

const DEFAULT_WINDOW: SavedWindow = { isDocked: false, dockedWidth: 460 };

function clamp(value: number, min: number, max: number) {
  return Math.max(min, Math.min(value, max));
}

// The window stays right of the sidebar, which is drawn over it.
function fit(box: Box, screen: Size, left: number): Box {
  const w = Math.min(Math.max(box.w, MIN_WIDTH), screen.w - left - 2 * MARGIN);
  const h = Math.min(Math.max(box.h, MIN_HEIGHT), screen.h - 2 * MARGIN);
  return {
    w,
    h,
    x: clamp(box.x, left + MARGIN, screen.w - w - MARGIN),
    y: clamp(box.y, MARGIN, screen.h - h - MARGIN),
  };
}

// Beside Nestor, who stands in the corner.
function defaultBox(screen: Size): Box {
  const h = Math.min(600, screen.h - 90);
  return { w: 580, h, x: screen.w - 580 - NESTOR_SIZE, y: screen.h - h - 74 };
}

function loadWindow(): SavedWindow {
  const parsed = SavedWindowSchema.safeParse(
    getLocalStorage<SavedWindow>(STORAGE_KEY)
  );
  return parsed.success ? parsed.data : DEFAULT_WINDOW;
}

const screenSize = (): Size => ({
  w: window.innerWidth,
  h: window.innerHeight,
});

function useScreenSize() {
  const [size, setSize] = useState(screenSize);

  useEffect(() => {
    const handleResize = () => setSize(screenSize());
    window.addEventListener("resize", handleResize);
    return () => window.removeEventListener("resize", handleResize);
  }, []);

  return size;
}

/** Follows where the page starts on screen, right of the sidebar. */
function usePageLeft(pageRef: RefObject<HTMLDivElement | null>) {
  const [left, setLeft] = useState(0);

  useEffect(() => {
    const page = pageRef.current;
    if (!page) {
      return;
    }
    const observer = new ResizeObserver(() =>
      setLeft(page.getBoundingClientRect().left)
    );
    observer.observe(page);
    return () => observer.disconnect();
  }, [pageRef]);

  return left;
}

/**
 * Holds how the chat is shown: hidden, docked on the right of the page or
 * floating over it. The browser remembers all of it but whether it is open.
 */
export function useAssistantWindow() {
  const screen = useScreenSize();
  const pageRef = useRef<HTMLDivElement>(null);
  const pageLeft = usePageLeft(pageRef);
  const [isOpen, setOpen] = useState(false);
  const [saved, setSaved] = useState(loadWindow);
  // The point on screen, while an answer is presented point by point.
  const [walkthrough, setWalkthrough] = useState<number>();

  useEffect(() => setLocalStorage(STORAGE_KEY, saved), [saved]);

  const update = (change: Partial<SavedWindow>) =>
    setSaved((previous) => ({ ...previous, ...change }));

  const canFold = screen.w < FOLDED_SIDEBAR_SCREEN;
  const widest = screen.w - (canFold ? 72 : 280) - PAGE_MIN_WIDTH;
  const canDock = widest >= MIN_WIDTH;
  const mode: "small" | "docked" | "floating" =
    screen.w < SMALL_SCREEN
      ? "small"
      : saved.isDocked && canDock
        ? "docked"
        : "floating";
  const fitDockedWidth = (width: number) => clamp(width, MIN_WIDTH, widest);
  const dockedWidth = fitDockedWidth(saved.dockedWidth);
  // The window gives way to the page during a walkthrough.
  const isShown = isOpen && walkthrough === undefined;

  return {
    screen,
    pageRef,
    mode,
    canDock,
    isOpen,
    setOpen,
    isShown,
    walkthrough,
    setWalkthrough,
    setDocked: (isDocked: boolean) => update({ isDocked }),
    box: fit(saved.box ?? defaultBox(screen), screen, pageLeft),
    setBox: (box: Box) => update({ box: fit(box, screen, pageLeft) }),
    dockedWidth,
    setDockedWidth: (width: number) =>
      update({ dockedWidth: fitDockedWidth(width) }),
    maxWidth: mode === "docked" ? widest : screen.w - pageLeft - 2 * MARGIN,
    /** What the docked window takes from the page. */
    pageInset: isShown && mode === "docked" ? dockedWidth : 0,
    // It stays folded during a walkthrough, so that the page moves less.
    foldsSidebar: isOpen && mode === "docked" && canFold,
  };
}

export type AssistantWindowState = ReturnType<typeof useAssistantWindow>;
