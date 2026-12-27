import { splitMarkdown } from "@plakar-ui/ui/components";

import {
  AssistantMessage,
  ChatMessage,
  ToolCall,
  UserMessage,
} from "~/hooks/use-assistant-chat";

export type Exchange = { question: UserMessage; answer: AssistantMessage };

/** Pairs each question with its answer. */
export function toExchanges(messages: ChatMessage[]): Exchange[] {
  return messages.flatMap((question, index) => {
    const answer = messages[index + 1];
    return question.role === "user" && answer?.role === "assistant"
      ? [{ question, answer }]
      : [];
  });
}

export function toolCallsOf(answer: AssistantMessage): ToolCall[] {
  return answer.parts.flatMap((part) =>
    part.type === "tool" ? [part.call] : []
  );
}

/** Writes a finished call as the command it stands for. */
export function commandOf({ name, input }: ToolCall): string | undefined {
  if (!input) {
    return undefined;
  }
  return Array.isArray(input.args)
    ? [name, ...input.args].join(" ")
    : `${name} ${JSON.stringify(input)}`;
}

// Shorter answers are read faster than they are presented.
const MIN_PRESENTED_LENGTH = 400;

/** Cuts a finished answer into points to present, if it has several. */
export function pointsOf(answer?: AssistantMessage): string[] {
  const last = answer?.parts.at(-1);
  if (
    answer?.status !== "done" ||
    last?.type !== "text" ||
    last.text.length <= MIN_PRESENTED_LENGTH
  ) {
    return [];
  }
  const points = splitMarkdown(last.text);
  return points.length > 1 ? points : [];
}

/** Tells what a streaming answer is at. */
export function phaseOf(
  answer: AssistantMessage
): "thinking" | "working" | "writing" {
  if (answer.parts.at(-1)?.type === "text") {
    return "writing";
  }
  return toolCallsOf(answer).length > 0 ? "working" : "thinking";
}

export function isMotionReduced() {
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

export function scrollBehavior(): ScrollBehavior {
  return isMotionReduced() ? "auto" : "smooth";
}
