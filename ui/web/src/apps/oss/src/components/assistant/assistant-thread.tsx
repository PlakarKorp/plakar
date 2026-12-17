import { Icon, IconButton, Typography } from "@plakar-ui/ui/components";
import clsx from "clsx";
import {
  RefObject,
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { Button } from "react-aria-components";

import { useAnswer } from "./answer-context";
import { AssistantMessage } from "./assistant-message";
import {
  commandOf,
  Exchange,
  scrollBehavior,
  toolCallsOf,
} from "./assistant.utils";
import { RowHighlight } from "./row-highlight";
import { haveSameIds, namedRefs, refAt } from "./row-refs";
import { ToolCallsAside } from "./tool-calls";

type AssistantThreadProps = {
  exchanges: Exchange[];
  // The exchange unfolded, if any.
  current?: Exchange;
  onToggle: (exchange: Exchange) => void;
  onRetry: () => void;
  isShown: boolean;
};

export function AssistantThread({
  exchanges,
  current,
  onToggle,
  onRetry,
  isShown,
}: AssistantThreadProps) {
  const scrollerRef = useRef<HTMLDivElement>(null);
  const answerRef = useRef<HTMLDivElement>(null);
  const { refs } = useAnswer();
  const { named, hasMore, height, measure } = useThreadView(
    scrollerRef,
    answerRef
  );
  const [hovered, setHovered] = useState<string>();
  const lastId = exchanges.at(-1)?.answer.id;
  const calls = current ? toolCallsOf(current.answer) : [];

  // A new question goes to the top, and its answer grows below: it is read from
  // its start, without the text moving under the eyes.
  useLayoutEffect(() => {
    const scroller = scrollerRef.current;
    const question = scroller?.querySelector(`[data-exchange="${lastId}"]`);
    if (scroller && question) {
      scroller.scrollTop +=
        question.getBoundingClientRect().top -
        scroller.getBoundingClientRect().top;
    }
  }, [lastId]);

  useEffect(measure, [measure, exchanges, current, refs]);

  const showMore = () =>
    scrollerRef.current?.scrollBy({
      top: scrollerRef.current.clientHeight * 0.8,
      behavior: scrollBehavior(),
    });

  return (
    <div className="flex min-h-0 flex-1">
      {isShown && <RowHighlight ids={hovered ? [hovered] : named} />}

      <div className="relative min-w-0 flex-1">
        <div
          ref={scrollerRef}
          onScroll={measure}
          onMouseOver={(event) => setHovered(refAt(event.target))}
          onMouseLeave={() => setHovered(undefined)}
          className="h-full overflow-y-auto overscroll-contain [scrollbar-width:thin]"
        >
          <div>
            {exchanges.map((exchange) => {
              const isUnfolded = exchange === current;
              return (
                <div
                  key={exchange.answer.id}
                  data-exchange={exchange.answer.id}
                  // Without this room, the last question could not go to the top.
                  style={{
                    minHeight:
                      isUnfolded && exchange.answer.id === lastId
                        ? height
                        : undefined,
                  }}
                >
                  <Button
                    aria-expanded={isUnfolded}
                    onPress={() => onToggle(exchange)}
                    className="border-secondary bg-overlay data-hovered:bg-tertiary data-focus-visible:outline-focus sticky top-0 z-3 flex w-full cursor-pointer items-start gap-2.5 border-b px-5 py-3 text-left outline-0 data-focus-visible:outline-2 data-focus-visible:-outline-offset-2"
                  >
                    <Icon
                      type={isUnfolded ? "chevron-down" : "chevron-right"}
                      size="xs"
                      className="text-tertiary mt-1 shrink-0"
                    />
                    <Typography
                      as="span"
                      weight="semibold"
                      className={clsx(
                        "text-primary min-w-0 text-[15px] leading-snug break-words",
                        isUnfolded
                          ? "line-clamp-4 whitespace-pre-wrap"
                          : "truncate"
                      )}
                    >
                      {exchange.question.text}
                    </Typography>
                  </Button>
                  {isUnfolded && (
                    <div ref={answerRef} className="px-5 pt-4 pb-5">
                      <AssistantMessage
                        message={exchange.answer}
                        onRetry={
                          exchange.answer.id === lastId ? onRetry : undefined
                        }
                      />
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </div>
        {hasMore && (
          <IconButton
            aria-label="More below"
            variant="secondary"
            icon="arrow-down"
            onPress={showMore}
            className="assistant-rise absolute! right-4 bottom-3 z-4 rounded-full! shadow-lg"
          />
        )}
      </div>

      {calls.some(commandOf) && (
        <aside className="border-secondary bg-secondary hidden w-68 shrink-0 overflow-y-auto border-l p-4 @min-[780px]/assistant:block">
          <ToolCallsAside calls={calls} />
        </aside>
      )}
    </div>
  );
}

/** Follows what the reader sees: the restore points named, and what is left. */
function useThreadView(
  scrollerRef: RefObject<HTMLDivElement | null>,
  answerRef: RefObject<HTMLDivElement | null>
) {
  const [named, setNamed] = useState<string[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [height, setHeight] = useState(0);

  const measure = useCallback(() => {
    const scroller = scrollerRef.current;
    if (!scroller) {
      return;
    }
    const frame = scroller.getBoundingClientRect();
    const next = namedRefs(scroller, (link) => {
      const box = link.getBoundingClientRect();
      return box.top >= frame.top && box.bottom <= frame.bottom;
    });
    setNamed((previous) => (haveSameIds(previous, next) ? previous : next));
    const answer = answerRef.current?.getBoundingClientRect();
    setHasMore(!!answer && answer.bottom > frame.bottom + 28);
    setHeight(scroller.clientHeight);
  }, [scrollerRef, answerRef]);

  useEffect(() => {
    const scroller = scrollerRef.current;
    if (!scroller?.firstElementChild) {
      return;
    }
    const observer = new ResizeObserver(measure);
    observer.observe(scroller);
    observer.observe(scroller.firstElementChild);
    return () => observer.disconnect();
  }, [scrollerRef, measure]);

  return { named, hasMore, height, measure };
}
