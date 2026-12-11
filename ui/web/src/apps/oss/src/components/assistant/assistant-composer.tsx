import { IconButton, Typography } from "@plakar-ui/ui/components";
import { KeyboardEvent, RefObject, useLayoutEffect, useState } from "react";

import { AssistantStatus } from "~/api/assistant/schema";

const MAX_HEIGHT = 140;

// Where the answers come from, and so where what the tools read goes.
function describeProvider({ model, provider, local }: AssistantStatus) {
  if (!model || !provider) {
    return "Answers come from a language model.";
  }
  return local
    ? `${model} on this machine. Nothing is sent elsewhere.`
    : `${model}. What it reads in this repository is sent to ${provider}.`;
}

type AssistantComposerProps = {
  status: AssistantStatus;
  isStreaming: boolean;
  onSend: (text: string) => void;
  onStop: () => void;
  ref: RefObject<HTMLTextAreaElement | null>;
};

export function AssistantComposer({
  status,
  isStreaming,
  onSend,
  onStop,
  ref,
}: AssistantComposerProps) {
  const [draft, setDraft] = useState("");
  const canSend = draft.trim() !== "" && !isStreaming;

  useLayoutEffect(() => {
    const area = ref.current;
    if (area) {
      area.style.height = "auto";
      area.style.height = `${Math.min(area.scrollHeight + 2, MAX_HEIGHT)}px`;
    }
  }, [ref, draft]);

  const submit = () => {
    if (canSend) {
      onSend(draft);
      setDraft("");
    }
  };

  const handleKeyDown = (event: KeyboardEvent) => {
    // Enter also ends a composition, with an input method.
    if (
      event.key === "Enter" &&
      !event.shiftKey &&
      !event.nativeEvent.isComposing
    ) {
      event.preventDefault();
      submit();
    }
  };

  return (
    <>
      <div className="border-secondary flex items-end gap-2 border-t p-2.5">
        <textarea
          ref={ref}
          aria-label="Message to the assistant"
          placeholder="Ask about restore points, files, sizes"
          rows={1}
          value={draft}
          onChange={(event) => setDraft(event.target.value)}
          onKeyDown={handleKeyDown}
          className="border-primary bg-primary text-primary placeholder:text-tertiary focus:border-accent block min-w-0 flex-1 resize-none rounded-lg border px-3 py-1.5 text-[15px] leading-6 outline-none"
        />
        {isStreaming ? (
          <IconButton
            aria-label="Stop"
            variant="secondary"
            icon="stop"
            onPress={onStop}
          />
        ) : (
          <IconButton
            aria-label="Send"
            icon="arrow-up"
            isDisabled={!canSend}
            onPress={submit}
          />
        )}
      </div>
      <Typography
        size="xs"
        className="bg-tertiary border-secondary text-tertiary border-t px-4 py-1.5"
      >
        {describeProvider(status)} Check answers before you act on them.
      </Typography>
    </>
  );
}
