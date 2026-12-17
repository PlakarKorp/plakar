import { Button, Typography } from "@plakar-ui/ui/components";
import { useNavigate } from "@tanstack/react-router";
import clsx from "clsx";
import { RefObject, useEffect, useLayoutEffect, useRef, useState } from "react";

import { useAnswer } from "./answer-context";
import { AnswerMarkdown } from "./answer-markdown";
import { scrollBehavior } from "./assistant.utils";
import { RowHighlight } from "./row-highlight";
import { haveSameIds, namedRefs, refAt, rowSelector } from "./row-refs";

import { NESTOR_SIZE } from "~/hooks/use-assistant-window";

const ROWS_PER_PAGE = 50;

function findRows(ids: string[]) {
  return ids.flatMap((id) => document.querySelector(rowSelector(id)) ?? []);
}

type WalkthroughProps = {
  question: string;
  points: string[];
  index: number;
  onStep: (index: number) => void;
  onLeave: () => void;
  isSmall: boolean;
};

/** Nestor goes through an answer, one point at a time, over the page. */
export function Walkthrough({
  question,
  points,
  index,
  onStep,
  onLeave,
  isSmall,
}: WalkthroughProps) {
  const { refs } = useAnswer();
  const navigate = useNavigate();
  const bubbleRef = useRef<HTMLDivElement>(null);
  const nextRef = useRef<HTMLButtonElement>(null);
  const [named, setNamed] = useState<string[]>([]);
  const [hovered, setHovered] = useState<string>();
  const { hasRows, arrow } = usePointedRows(named, bubbleRef);
  const isLast = index === points.length - 1;

  const step = (next: number) => {
    if (next < 0 || next >= points.length) {
      return;
    }
    setHovered(undefined);
    onStep(next);
    nextRef.current?.focus({ preventScroll: true });
  };

  // Opens the page of the list that holds the first of them.
  const showRows = () => {
    const ref = [...refs.values()].find(({ id }) => id === named[0]);
    void navigate({
      to: "/snapshots",
      search: {
        page: Math.floor((ref?.index ?? 0) / ROWS_PER_PAGE),
        per_page: ROWS_PER_PAGE,
      },
    });
  };

  useEffect(() => nextRef.current?.focus({ preventScroll: true }), []);

  useLayoutEffect(() => {
    const next = bubbleRef.current ? namedRefs(bubbleRef.current) : [];
    setNamed((previous) => (haveSameIds(previous, next) ? previous : next));
  }, [points, index, refs]);

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !event.defaultPrevented) {
        onLeave();
      }
    };
    document.addEventListener("keydown", handleKeyDown);
    return () => document.removeEventListener("keydown", handleKeyDown);
  }, [onLeave]);

  return (
    <>
      <RowHighlight ids={hovered ? [hovered] : named} />
      {arrow && (
        <svg
          aria-hidden
          data-assistant
          className="pointer-events-none fixed inset-0 z-40 size-full stroke-(--outline-color-focus)"
          fill="none"
          strokeWidth={2}
          strokeLinecap="round"
          strokeLinejoin="round"
        >
          <path d={arrow} />
        </svg>
      )}

      <div
        role="region"
        aria-label="Walkthrough"
        data-assistant
        onKeyDown={(event) => {
          if (event.key === "ArrowRight") step(index + 1);
          if (event.key === "ArrowLeft") step(index - 1);
        }}
        className="assistant-arrive fixed z-41 origin-bottom-right"
        style={{
          right: isSmall ? 8 : NESTOR_SIZE + 10,
          left: isSmall ? 8 : undefined,
          bottom: `calc(var(--page-floor) + ${isSmall ? NESTOR_SIZE + 18 : 22}px)`,
        }}
      >
        <div
          ref={bubbleRef}
          onMouseMove={(event) => {
            // The bubble can also appear under a pointer that does not move.
            if (event.movementX !== 0 || event.movementY !== 0) {
              setHovered(refAt(event.target));
            }
          }}
          onMouseLeave={() => setHovered(undefined)}
          className={clsx(
            "border-accent-heavy bg-overlay flex flex-col overflow-hidden rounded-[20px] border-2 shadow-2xl dark:border-(--text-color-quaternary)",
            !isSmall && "w-fit max-w-[min(800px,calc(100vw-9rem))] min-w-115"
          )}
        >
          <div className="flex items-start gap-2 pt-3 pr-3 pl-5">
            <Typography
              size="sm"
              className="text-tertiary line-clamp-2 w-0 min-w-0 flex-1"
            >
              {question}
            </Typography>
            <Button
              variant="tertiary"
              size="sm"
              leftIcon="close"
              onPress={onLeave}
            >
              Leave
            </Button>
          </div>

          <div
            key={index}
            aria-live="polite"
            className="assistant-rise max-h-[min(500px,54dvh)] overflow-y-auto overscroll-contain px-5 pt-2 pb-4 [scrollbar-width:thin] max-sm:max-h-[36dvh] lg:[&_:is(p,ul,ol)]:max-w-105!"
          >
            <AnswerMarkdown content={points[index]} />
          </div>

          <div className="border-secondary flex items-center gap-2 border-t py-2 pr-2.5 pl-5">
            <div aria-hidden className="flex items-center gap-1.5">
              {points.map((_, dot) => (
                <span
                  key={dot}
                  className={clsx(
                    "h-2 rounded-full transition-[width]",
                    dot === index ? "bg-accent w-6" : "bg-accent/25 w-2"
                  )}
                />
              ))}
            </div>
            <Typography
              as="span"
              size="sm"
              className="text-tertiary flex-1 whitespace-nowrap tabular-nums"
            >
              {index + 1} of {points.length}
            </Typography>
            {named.length > 0 && !hasRows && (
              <Button
                variant="accent-quaternary"
                size="sm"
                leftIcon="bullseye"
                onPress={showRows}
              >
                Show me
              </Button>
            )}
            {index > 0 && (
              <Button
                variant="secondary"
                size="sm"
                onPress={() => step(index - 1)}
              >
                Previous
              </Button>
            )}
            <Button
              ref={nextRef}
              size="sm"
              rightIcon={isLast ? "check" : "arrow-right"}
              onPress={() => (isLast ? onLeave() : step(index + 1))}
            >
              {isLast ? "Done" : "Next"}
            </Button>
          </div>
        </div>
        {!isSmall && <BubbleTail />}
      </div>
    </>
  );
}

function BubbleTail() {
  return (
    <svg
      aria-hidden
      viewBox="0 0 26 24"
      className="absolute -right-[22px] bottom-[18px] h-6 w-[26px] fill-(--background-color-overlay) stroke-(--border-color-accent-heavy) dark:stroke-(--text-color-quaternary)"
    >
      <path
        d="M2 1 C9 11 16 15 24 16 C17 21 9 22 2 20"
        strokeWidth="2"
        strokeLinejoin="round"
      />
      <path d="M0 2.2H3V19H0z" stroke="none" />
    </svg>
  );
}

/**
 * Brings the rows of restore points above the bubble, and follows them to draw
 * an arrow from one to the other.
 */
function usePointedRows(
  ids: string[],
  bubbleRef: RefObject<HTMLDivElement | null>
) {
  const [hasRows, setHasRows] = useState(true);
  // The path to draw.
  const [arrow, setArrow] = useState<string>();

  useEffect(() => {
    let frame = 0;
    const startedAt = performance.now();
    let isRevealed = ids.length === 0;

    const follow = () => {
      frame = requestAnimationFrame(follow);
      const bubble = bubbleRef.current?.getBoundingClientRect();
      const page = document.querySelector("#main_scroll");
      if (!bubble || !page) {
        return;
      }
      const rows = findRows(ids).map((row) => row.getBoundingClientRect());
      const elapsed = performance.now() - startedAt;
      // A page that loads has no rows yet.
      if (rows.length > 0 || elapsed > 1000) {
        setHasRows(rows.length > 0);
      }

      const pageTop = page.getBoundingClientRect().top;
      const top = Math.min(...rows.map((row) => row.top));
      const bottom = Math.max(...rows.map((row) => row.bottom));

      // Once the window has left and the bubble has its size.
      if (!isRevealed && rows.length > 0 && elapsed > 400) {
        isRevealed = true;
        const hasRoom = bottom - top < bubble.top - pageTop - 40;
        if (hasRoom && (bottom > bubble.top - 30 || top < pageTop)) {
          page.scrollBy({
            top: bottom - bubble.top + 48,
            behavior: scrollBehavior(),
          });
        }
      }

      setArrow(
        rows.length > 0 && top >= pageTop && bottom + 16 < bubble.top
          ? `M${bubble.left + 48} ${bubble.top} V${bottom + 4} m-5 7 l5 -7 l5 7`
          : undefined
      );
    };
    frame = requestAnimationFrame(follow);
    return () => cancelAnimationFrame(frame);
  }, [ids, bubbleRef]);

  return { hasRows, arrow };
}
