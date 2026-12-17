import {
  Alert,
  Button,
  Spinner,
  Tag,
  Typography,
} from "@plakar-ui/ui/components";

import { AnswerMarkdown } from "./answer-markdown";
import { phaseOf, toolCallsOf } from "./assistant.utils";
import { ToolCalls } from "./tool-calls";

import { AssistantMessage as Message } from "~/hooks/use-assistant-chat";

type AssistantMessageProps = {
  message: Message;
  onRetry?: () => void;
};

export function AssistantMessage({ message, onRetry }: AssistantMessageProps) {
  const calls = toolCallsOf(message);
  const phase = phaseOf(message);

  return (
    <div className="flex flex-col gap-4">
      {message.parts.map(
        (part, index) =>
          part.type === "text" && (
            <AnswerMarkdown key={index} content={part.text} />
          )
      )}

      {message.status === "streaming" && phase !== "writing" && (
        <div className="text-tertiary flex items-center gap-2">
          <Spinner size="sm" className="h-auto" inheritColor />
          <Typography size="sm">
            {phase === "thinking" ? "Thinking…" : "Working…"}
          </Typography>
        </div>
      )}

      {message.status === "stopped" && (
        <Tag variant="default" size="xs" className="self-start">
          Stopped
        </Tag>
      )}

      {message.status === "error" && (
        <Alert
          variant="error"
          size="sm"
          title="I could not answer"
          actions={
            onRetry && (
              <Button
                variant="secondary"
                size="sm"
                leftIcon="arrow-rotate-left"
                onPress={onRetry}
              >
                Try again
              </Button>
            )
          }
        >
          {message.error}
        </Alert>
      )}

      {message.status === "done" && message.explanation && (
        <Alert variant="warning" size="sm" title="The assistant declined">
          {message.explanation}
        </Alert>
      )}

      {message.status === "done" && message.stopReason === "max_tokens" && (
        <Alert variant="warning" size="sm" title="The answer was cut short">
          It reached the length limit. Ask for the rest, or a narrower question.
        </Alert>
      )}

      <div className="@min-[780px]/assistant:hidden">
        <ToolCalls calls={calls} />
      </div>
    </div>
  );
}
