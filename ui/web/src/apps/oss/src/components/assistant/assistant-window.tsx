import { Button, IconButton, Typography } from "@plakar-ui/ui/components";
import clsx from "clsx";
import { PointerEvent, PropsWithChildren, useState } from "react";

import {
  AssistantWindowState,
  Box,
  MIN_HEIGHT,
  MIN_WIDTH,
  NESTOR_SIZE,
} from "~/hooks/use-assistant-window";

// Dropped this close to the right edge, the window docks.
const SNAP_DISTANCE = 56;
// Pulled this far from the right edge, it comes off.
const PULL_DISTANCE = 40;

type Edge = "n" | "s" | "e" | "w" | "nw" | "ne" | "sw" | "se";

const EDGES: Record<Edge, string> = {
  n: "inset-x-3 -top-1 h-2 cursor-ns-resize",
  s: "inset-x-3 -bottom-1 h-2 cursor-ns-resize",
  e: "inset-y-3 -right-1 w-2 cursor-ew-resize",
  w: "inset-y-3 -left-1 w-2 cursor-ew-resize",
  nw: "-top-1.5 -left-1.5 size-4 cursor-nwse-resize",
  se: "-right-1.5 -bottom-1.5 size-4 cursor-nwse-resize",
  ne: "-top-1.5 -right-1.5 size-4 cursor-nesw-resize",
  sw: "-bottom-1.5 -left-1.5 size-4 cursor-nesw-resize",
};

// What is dragged, the title bar or an edge, and where it started from.
type Drag = { edge?: Edge; x: number; y: number; box: Box };

function resize(box: Box, edge: Edge, dx: number, dy: number): Box {
  const next = { ...box };
  if (edge.includes("e")) next.w = Math.max(MIN_WIDTH, box.w + dx);
  if (edge.includes("s")) next.h = Math.max(MIN_HEIGHT, box.h + dy);
  if (edge.includes("w")) {
    next.w = Math.max(MIN_WIDTH, box.w - dx);
    next.x = box.x + box.w - next.w;
  }
  if (edge.includes("n")) {
    next.h = Math.max(MIN_HEIGHT, box.h - dy);
    next.y = box.y + box.h - next.h;
  }
  return next;
}

type AssistantWindowProps = PropsWithChildren<{
  view: AssistantWindowState;
  canReset: boolean;
  onReset: () => void;
}>;

export function AssistantWindow({
  view,
  canReset,
  onReset,
  children,
}: AssistantWindowProps) {
  const { mode, screen, isShown } = view;
  const [drag, setDrag] = useState<Drag>();
  const [willDock, setWillDock] = useState(false);
  const isDocked = mode === "docked";
  const isSmall = mode === "small";

  const smallWidth = Math.min(560, screen.w - 16);
  const smallHeight = Math.min(600, screen.h * 0.68);
  const box = {
    docked: {
      x: screen.w - view.dockedWidth,
      y: 0,
      w: view.dockedWidth,
      h: screen.h,
    },
    small: {
      x: screen.w - smallWidth - 8,
      y: screen.h - smallHeight - 8,
      w: smallWidth,
      h: smallHeight,
    },
    floating: view.box,
  }[mode];

  const handleDragStart = (edge?: Edge) => (event: PointerEvent) => {
    if (
      isSmall ||
      event.button !== 0 ||
      (event.target instanceof Element && event.target.closest("button"))
    ) {
      return;
    }
    event.currentTarget.setPointerCapture(event.pointerId);
    setDrag({ edge, x: event.clientX, y: event.clientY, box });
  };

  const handleDrag = (event: PointerEvent) => {
    if (!drag) {
      return;
    }
    const dx = event.clientX - drag.x;
    const dy = event.clientY - drag.y;

    if (drag.edge) {
      if (isDocked) {
        view.setDockedWidth(drag.box.w - dx);
      } else {
        view.setBox(resize(drag.box, drag.edge, dx, dy));
      }
    } else if (!isDocked) {
      view.setBox({ ...drag.box, x: drag.box.x + dx, y: drag.box.y + dy });
      setWillDock(view.canDock && event.clientX > screen.w - SNAP_DISTANCE);
    } else if (dx < -PULL_DISTANCE) {
      // It comes off under the pointer, at the size it had.
      const free = {
        ...view.box,
        x: event.clientX - view.box.w / 2,
        y: event.clientY - 22,
      };
      view.setDocked(false);
      view.setBox(free);
      setDrag({ x: event.clientX, y: event.clientY, box: free });
    }
  };

  const handleDragEnd = () => {
    if (drag && willDock) {
      // Undocked later, it goes back to where this drag started.
      view.setBox(drag.box);
      view.setDocked(true);
    }
    setWillDock(false);
    setDrag(undefined);
  };

  const dragHandlers = (edge?: Edge) => ({
    onPointerDown: handleDragStart(edge),
    onPointerMove: handleDrag,
    onPointerUp: handleDragEnd,
    onPointerCancel: handleDragEnd,
  });

  return (
    <>
      <div
        aria-hidden
        data-assistant
        className={clsx(
          "border-accent bg-accent/10 pointer-events-none fixed inset-y-2 right-2 z-40 rounded-xl border-2 border-dashed transition-opacity duration-150",
          willDock ? "opacity-100" : "opacity-0"
        )}
        style={{ width: view.dockedWidth - 16 }}
      />

      <section
        aria-label="Assistant"
        data-assistant
        inert={!isShown}
        onKeyDown={(event) => {
          if (event.key === "Escape") {
            view.setOpen(false);
          }
        }}
        className={clsx(
          "bg-overlay border-primary fixed z-41 flex flex-col",
          isDocked ? "border-l" : "rounded-xl border shadow-2xl",
          !drag &&
            "transition-[left,top,width,height,scale,translate,opacity] duration-280 ease-out",
          // Shows what is behind while it moves.
          drag && !drag.edge && !isDocked && "opacity-95",
          // It leaves without being resized, so it comes back as it was: docked
          // it slides out, otherwise it goes into Nestor.
          !isShown && [
            "invisible",
            isDocked
              ? "translate-x-full [transition:translate_280ms_ease-out,visibility_0s_280ms]"
              : "scale-25 opacity-0 [transition:scale_220ms_ease-in,opacity_180ms_ease-in,visibility_0s_220ms]",
          ]
        )}
        style={{
          left: box.x,
          top: isSmall ? `calc(${box.y}px - var(--page-floor))` : box.y,
          width: box.w,
          height: box.h,
          transformOrigin: `${screen.w - NESTOR_SIZE / 2 - box.x}px ${screen.h - NESTOR_SIZE / 2 - box.y}px`,
        }}
      >
        <header
          {...dragHandlers()}
          className={clsx(
            "bg-tertiary border-secondary flex h-11 shrink-0 items-center gap-1 border-b pr-2 pl-4 select-none",
            !isDocked && "rounded-t-[11px]",
            !isSmall && ["touch-none", drag ? "cursor-grabbing" : "cursor-grab"]
          )}
        >
          <Typography
            as="h2"
            size="sm"
            weight="semibold"
            className="text-primary flex-1"
          >
            Ask Nestor
          </Typography>
          {canReset && (
            <IconButton
              aria-label="New conversation"
              tooltip={isShown ? "New conversation" : undefined}
              variant="tertiary"
              size="sm"
              icon="plus"
              onPress={onReset}
            />
          )}
          {view.canDock && (
            <Button
              variant="tertiary"
              size="sm"
              leftIcon={isDocked ? "clone" : "sidebar-right"}
              onPress={() => view.setDocked(!isDocked)}
            >
              {isDocked ? "Undock" : "Dock"}
            </Button>
          )}
          <IconButton
            aria-label="Hide"
            tooltip={isShown ? "Hide. The conversation stays." : undefined}
            variant="tertiary"
            size="sm"
            icon="minus"
            onPress={() => view.setOpen(false)}
          />
        </header>

        <div
          className={clsx(
            "@container/assistant flex min-h-0 flex-1 flex-col",
            // The radius of the window, inside its border.
            !isDocked && "overflow-hidden rounded-b-[11px]"
          )}
        >
          {children}
        </div>

        {mode === "floating" &&
          (Object.keys(EDGES) as Edge[]).map((edge) => (
            <div
              key={edge}
              {...dragHandlers(edge)}
              className={clsx("absolute touch-none", EDGES[edge])}
            />
          ))}
        {isDocked && (
          <div
            {...dragHandlers("w")}
            className="group absolute inset-y-0 -left-1 z-10 w-2 cursor-ew-resize touch-none"
          >
            {/* A thin line on the border; the area to grab is wider. */}
            <span
              className={clsx(
                "bg-accent absolute inset-y-0 left-[3px] w-0.5 transition-opacity duration-150",
                drag?.edge
                  ? "opacity-100"
                  : "opacity-0 group-hover:opacity-100 group-hover:delay-100"
              )}
            />
          </div>
        )}
      </section>
    </>
  );
}
