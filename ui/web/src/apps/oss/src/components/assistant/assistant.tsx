import "./assistant.css";

import { useElementSize } from "@plakar-ui/common/hooks";
import { Button, EmptyList } from "@plakar-ui/ui/components";
import { useQuery } from "@tanstack/react-query";
import { useRouterState } from "@tanstack/react-router";
import clsx from "clsx";
import {
  PropsWithChildren,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";

import { AnswerContext } from "./answer-context";
import { AssistantComposer } from "./assistant-composer";
import { AssistantSetup } from "./assistant-setup";
import { AssistantThread } from "./assistant-thread";
import { AssistantWelcome } from "./assistant-welcome";
import { AssistantWindow } from "./assistant-window";
import { pageLabelFor, suggestionsFor } from "./assistant.constants";
import { phaseOf, pointsOf, toExchanges, toolCallsOf } from "./assistant.utils";
import { Nestor, NestorState } from "./nestor";
import { Walkthrough } from "./walkthrough";

import { getAssistantStatusQueryOptions } from "~/api/assistant/queries";
import { AssistantMessage, useAssistantChat } from "~/hooks/use-assistant-chat";
import { useAssistantPage } from "~/hooks/use-assistant-page";
import {
  AssistantWindowState,
  NESTOR_SIZE,
} from "~/hooks/use-assistant-window";
import { useRestorePointRefs } from "~/hooks/use-restore-point-refs";

// See the container queries of the thread.
const ASIDE_FROM = 780;
const ASIDE_WIDTH = 272;

function stateOf(answer?: AssistantMessage): NestorState {
  if (!answer) {
    return "greeting";
  }
  switch (answer.status) {
    case "streaming": {
      const phase = phaseOf(answer);
      return phase === "writing" ? "idle" : phase;
    }
    case "stopped":
      return "idle";
    default:
      return answer.status;
  }
}

type AssistantProps = {
  view: AssistantWindowState;
};

/** The chat, and Nestor who opens it. The conversation outlives the window. */
export function Assistant({ view }: AssistantProps) {
  const { mode, isOpen, setOpen, isShown, walkthrough, setWalkthrough } = view;
  const chat = useAssistantChat();
  const statusQuery = useQuery(getAssistantStatusQueryOptions());
  const status = statusQuery.data;
  const page = useAssistantPage();
  const pathname = useRouterState({ select: (s) => s.location.pathname });
  const pageLabel = pageLabelFor(page, pathname);
  const refs = useRestorePointRefs(chat.messages, chat.isStreaming);

  /* Conversation */

  const exchanges = useMemo(() => toExchanges(chat.messages), [chat.messages]);
  const last = exchanges.at(-1);
  // The last exchange is unfolded, until the reader picks another one.
  const [picked, setPicked] = useState<{ lastId?: number; id?: number }>({});
  const unfoldedId =
    picked.lastId === last?.answer.id ? picked.id : last?.answer.id;
  const current = exchanges.find(({ answer }) => answer.id === unfoldedId);

  const [seenId, setSeenId] = useState<number>();
  const finishedId = chat.isStreaming ? undefined : last?.answer.id;
  const isUnread = finishedId !== undefined && finishedId !== seenId;
  if (isOpen && isUnread) {
    setSeenId(finishedId);
  }

  /* Walkthrough */

  const answer = current?.answer;
  const points = useMemo(() => pointsOf(answer), [answer]);
  const isPresenting = walkthrough !== undefined;
  const leaveWalkthrough = useCallback(
    () => setWalkthrough(undefined),
    [setWalkthrough]
  );

  /* Focus */

  const composerRef = useRef<HTMLTextAreaElement>(null);
  const presentRef = useRef<HTMLButtonElement>(null);
  const nestorRef = useRef<HTMLButtonElement>(null);
  const previousRef = useRef({ isOpen, isPresenting });
  useEffect(() => {
    const previous = previousRef.current;
    previousRef.current = { isOpen, isPresenting };
    if (previous.isPresenting && !isPresenting) {
      presentRef.current?.focus({ preventScroll: true });
    } else if (!previous.isOpen && isOpen) {
      composerRef.current?.focus({ preventScroll: true });
    } else if (previous.isOpen && !isOpen) {
      nestorRef.current?.focus({ preventScroll: true });
    }
  }, [isOpen, isPresenting]);

  /* Nestor */

  // In the panel he stands on the composer, whose height changes.
  const footer = useElementSize<HTMLDivElement>();
  const [wasOpened, setWasOpened] = useState(false);
  if (isOpen && !wasOpened) {
    setWasOpened(true);
  }

  const hasLedge = mode !== "floating";
  const isInPanel = isShown && hasLedge;
  const hasText = !!last?.answer.parts.some((part) => part.type === "text");

  const getNestorState = (): NestorState => {
    if (!isOpen || !status?.enabled) {
      return "idle";
    }
    if (isPresenting) {
      return walkthrough === points.length - 1 ? "done" : "presenting";
    }
    return stateOf(last?.answer);
  };

  const getNestorBottom = () => {
    if (!isInPanel) {
      return "var(--page-floor)";
    }
    return mode === "small"
      ? `calc(var(--page-floor) + ${footer.height + 9}px)`
      : `${footer.height}px`;
  };

  // What the end of the page leaves free for him, or for the bubble.
  const getRoom = () => {
    if (isPresenting) {
      return "60vh";
    }
    if (isInPanel) {
      return "0px";
    }
    // The same open or closed: opening the chat must not change the page.
    return `${NESTOR_SIZE - 32}px`;
  };

  const presentButton = points.length > 0 && (
    <Button
      ref={presentRef}
      variant="accent-tertiary"
      size="sm"
      leftIcon="play"
      className="assistant-rise py-1.5!"
      onPress={() => setWalkthrough(0)}
    >
      Walk me through it
    </Button>
  );

  const handleFitTable = (missing: number) => {
    const width = mode === "docked" ? view.dockedWidth : view.box.w;
    let next = width + missing;
    // From some width on, the commands move beside the answer. Make room for
    // them too, or stay below.
    if (
      width < ASIDE_FROM &&
      next >= ASIDE_FROM &&
      answer &&
      toolCallsOf(answer).length > 0
    ) {
      next =
        next + ASIDE_WIDTH <= view.maxWidth
          ? next + ASIDE_WIDTH
          : ASIDE_FROM - 1;
    }
    if (mode === "docked") {
      view.setDockedWidth(next);
    } else {
      view.setBox({ ...view.box, x: view.box.x + width - next, w: next });
    }
  };

  return (
    <AnswerContext
      value={{
        refs,
        onFitTable: isShown && mode !== "small" ? handleFitTable : undefined,
      }}
    >
      <style>{`:root { --assistant-room: ${getRoom()}; }`}</style>

      <Nestor
        ref={nestorRef}
        state={getNestorState()}
        isInPanel={isInPanel}
        stance={!isOpen ? "peek" : isInPanel && hasText ? "low" : "up"}
        bottom={getNestorBottom()}
        hasAllPoses={wasOpened}
        badge={
          isOpen
            ? undefined
            : chat.isStreaming
              ? "busy"
              : isUnread
                ? "unread"
                : undefined
        }
        beat={walkthrough}
        label={
          isPresenting
            ? "Back to the answer"
            : isOpen
              ? "Hide the assistant"
              : "Ask Nestor"
        }
        onPress={() => (isPresenting ? leaveWalkthrough() : setOpen(!isOpen))}
      />

      {isPresenting && current && (
        <Walkthrough
          question={current.question.text}
          points={points}
          index={walkthrough}
          onStep={setWalkthrough}
          onLeave={leaveWalkthrough}
          isSmall={mode === "small"}
        />
      )}

      <AssistantWindow
        view={view}
        canReset={exchanges.length > 0}
        onReset={() => {
          chat.reset();
          composerRef.current?.focus({ preventScroll: true });
        }}
      >
        {!status ? (
          <div className="min-h-0 flex-1 overflow-y-auto">
            {statusQuery.isError && (
              <EmptyList
                size="sm"
                title="Unable to reach the assistant"
                description={statusQuery.error.message}
                actions={[
                  {
                    children: "Retry",
                    variant: "secondary",
                    onPress: () => statusQuery.refetch(),
                  },
                ]}
              />
            )}
          </div>
        ) : !status.enabled ? (
          <AssistantSetup />
        ) : exchanges.length === 0 ? (
          <AssistantWelcome
            pageLabel={pageLabel}
            suggestions={suggestionsFor(page)}
            onSend={(text) => chat.send(text, page)}
          />
        ) : (
          <AssistantThread
            exchanges={exchanges}
            current={current}
            onToggle={({ answer }) =>
              setPicked({
                lastId: last?.answer.id,
                id: answer.id === unfoldedId ? undefined : answer.id,
              })
            }
            onRetry={chat.retry}
            isShown={isShown}
          />
        )}

        {hasLedge ? (
          <Ledge isLow={hasText}>
            {presentButton ||
              (status?.enabled ? (
                <>You are on {pageLabel}</>
              ) : (
                status && "I will be here once Plakar starts with a model."
              ))}
          </Ledge>
        ) : (
          presentButton && (
            <div className="border-secondary flex shrink-0 border-t p-2.5">
              {presentButton}
            </div>
          )
        )}

        <div ref={footer.ref} className="shrink-0">
          {status?.enabled && (
            <AssistantComposer
              ref={composerRef}
              status={status}
              isStreaming={chat.isStreaming}
              onSend={(text) => chat.send(text, page)}
              onStop={chat.stop}
            />
          )}
        </div>
      </AssistantWindow>
    </AnswerContext>
  );
}

type LedgeProps = PropsWithChildren<{ isLow: boolean }>;

/** Where Nestor stands in the panel, so that he covers nothing. */
function Ledge({ isLow, children }: LedgeProps) {
  return (
    <div
      className={clsx(
        "border-secondary text-tertiary flex shrink-0 items-center border-t pr-21 pl-5 text-sm transition-[height] duration-450 ease-out",
        isLow ? "h-13" : "h-18.5"
      )}
    >
      {children}
    </div>
  );
}
