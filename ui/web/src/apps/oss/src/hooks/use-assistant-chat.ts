import { useRef, useState } from "react";

import {
  ConversationLostError,
  forgetAssistantConversation,
  sendAssistantMessage,
} from "~/api/assistant/api";
import { AssistantEvent, AssistantPage } from "~/api/assistant/schema";

type ToolInput = Extract<
  AssistantEvent,
  { name: "tool_result" }
>["data"]["input"];

export type ToolCall = {
  id: string;
  name: string;
  input?: ToolInput;
  output?: string;
  isError?: boolean;
  truncated?: boolean;
};

type AssistantPart =
  { type: "text"; text: string } | { type: "tool"; call: ToolCall };

export type AssistantMessage = {
  id: number;
  role: "assistant";
  parts: AssistantPart[];
  // streaming while the answer arrives; stopped when the reader interrupted
  // it; error when the server or the network gave up on it.
  status: "streaming" | "done" | "stopped" | "error";
  error?: string;
  stopReason?: string;
  explanation?: string;
};

export type UserMessage = {
  id: number;
  role: "user";
  text: string;
  // The page it was asked from.
  page: AssistantPage;
};

export type ChatMessage = UserMessage | AssistantMessage;

function appendText(message: AssistantMessage, text: string): AssistantMessage {
  const last = message.parts[message.parts.length - 1];
  if (last?.type === "text") {
    return {
      ...message,
      parts: [
        ...message.parts.slice(0, -1),
        { ...last, text: last.text + text },
      ],
    };
  }
  return { ...message, parts: [...message.parts, { type: "text", text }] };
}

function applyEvent(
  message: AssistantMessage,
  event: AssistantEvent
): AssistantMessage {
  switch (event.name) {
    case "text":
      return appendText(message, event.data.text);
    case "tool_use":
      return {
        ...message,
        parts: [
          ...message.parts,
          {
            type: "tool",
            call: { id: event.data.id, name: event.data.name },
          },
        ],
      };
    case "tool_result":
      return {
        ...message,
        parts: message.parts.map((part) =>
          part.type === "tool" && part.call.id === event.data.id
            ? {
                ...part,
                call: {
                  ...part.call,
                  input: event.data.input,
                  output: event.data.output,
                  isError: event.data.is_error,
                  truncated: event.data.truncated,
                },
              }
            : part
        ),
      };
    case "done":
      return {
        ...message,
        status: "done",
        stopReason: event.data.stop_reason,
        explanation: event.data.explanation,
      };
    case "error":
      return { ...message, status: "error", error: event.data.message };
    case "conversation":
      return message;
  }
}

// A message on its way.
type Request = {
  controller: AbortController;
  conversationId?: string;
};

/**
 * Holds one conversation with the assistant: the messages shown, and the
 * answer in progress. The server keeps the history; this side keeps its ID.
 */
export function useAssistantChat() {
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [isStreaming, setIsStreaming] = useState(false);
  const conversationRef = useRef<string | undefined>(undefined);
  const requestRef = useRef<Request | null>(null);
  const nextIdRef = useRef(1);

  const updateAnswer = (
    update: (message: AssistantMessage) => AssistantMessage
  ) => {
    setMessages((previous) => {
      const last = previous[previous.length - 1];
      if (!last || last.role !== "assistant") {
        return previous;
      }
      return [...previous.slice(0, -1), update(last)];
    });
  };

  const ask = async (
    text: string,
    page: AssistantPage,
    previous: ChatMessage[]
  ) => {
    const message = text.trim();
    if (message === "" || requestRef.current) {
      return;
    }

    const request: Request = {
      controller: new AbortController(),
      conversationId: conversationRef.current,
    };
    const { signal } = request.controller;
    // A reset drops the request: its answer is no longer shown.
    const isCurrent = () => requestRef.current === request;
    requestRef.current = request;
    setIsStreaming(true);
    setMessages([
      ...previous,
      { id: nextIdRef.current++, role: "user", text: message, page },
      {
        id: nextIdRef.current++,
        role: "assistant",
        parts: [],
        status: "streaming",
      },
    ]);

    const update = (change: (answer: AssistantMessage) => AssistantMessage) =>
      isCurrent() && updateAnswer(change);

    try {
      await sendAssistantMessage({
        conversationId: request.conversationId,
        message,
        page,
        signal,
        onEvent: (event) => {
          if (event.name !== "conversation") {
            update((answer) => applyEvent(answer, event));
            return;
          }
          request.conversationId = event.data.id;
          if (isCurrent()) {
            conversationRef.current = event.data.id;
          } else {
            request.controller.abort();
          }
        },
      });
      // A stream that ends without done or error was cut by the network.
      update((answer) =>
        answer.status === "streaming"
          ? {
              ...answer,
              status: "error",
              error: "The answer ended before it was complete.",
            }
          : answer
      );
    } catch (error) {
      if (isCurrent() && error instanceof ConversationLostError) {
        conversationRef.current = undefined;
      }
      update((answer) =>
        signal.aborted
          ? { ...answer, status: "stopped" }
          : {
              ...answer,
              status: "error",
              error: error instanceof Error ? error.message : String(error),
            }
      );
    } finally {
      if (isCurrent()) {
        requestRef.current = null;
        setIsStreaming(false);
      } else if (request.conversationId) {
        void forgetAssistantConversation(request.conversationId);
      }
    }
  };

  const send = (text: string, page: AssistantPage) =>
    void ask(text, page, messages);

  /** Asks the last question again, in place of the answer it got. */
  const retry = () => {
    const question = messages.at(-2);
    if (question?.role === "user") {
      void ask(question.text, question.page, messages.slice(0, -2));
    }
  };

  const stop = () => requestRef.current?.controller.abort();

  const reset = () => {
    const request = requestRef.current;
    const conversationId = conversationRef.current;
    requestRef.current = null;
    conversationRef.current = undefined;
    setIsStreaming(false);
    setMessages([]);
    if (request) {
      // The server names a new conversation in its first event. Until then,
      // keep listening: it could not be forgotten without its ID.
      if (request.conversationId) {
        request.controller.abort();
      }
    } else if (conversationId) {
      void forgetAssistantConversation(conversationId);
    }
  };

  return { messages, isStreaming, send, retry, stop, reset };
}
