import { Tag, Typography } from "@plakar-ui/ui/components";
import clsx from "clsx";
import { useState } from "react";
import { Button } from "react-aria-components";

import { commandOf } from "./assistant.utils";

import { ToolCall } from "~/hooks/use-assistant-chat";

type ToolCallsProps = {
  calls: ToolCall[];
};

/** The commands behind an answer. Each one opens on what it returned. */
export function ToolCalls({ calls }: ToolCallsProps) {
  const [openId, setOpenId] = useState<string>();
  const finished = calls.filter((call) => commandOf(call));
  const open = finished.find((call) => call.id === openId);

  if (finished.length === 0) {
    return null;
  }

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap gap-1.5">
        {finished.map((call, index) => (
          <Button
            key={call.id}
            aria-expanded={call === open}
            onPress={() => setOpenId(call === open ? undefined : call.id)}
            className={clsx(
              "border-secondary data-hovered:bg-primary-hover data-focus-visible:outline-focus flex max-w-full cursor-pointer items-center gap-1.5 rounded-md border px-2 py-0.5 text-left outline-0 data-focus-visible:outline-2",
              call === open && "bg-tertiary"
            )}
          >
            <Typography as="span" size="xs" className="text-tertiary">
              {index + 1}
            </Typography>
            <Typography
              as="span"
              size="xs"
              monospace
              className="text-secondary min-w-0 truncate"
            >
              {commandOf(call)}
            </Typography>
            {call.isError && (
              <Tag variant="red" size="xs">
                Failed
              </Tag>
            )}
          </Button>
        ))}
      </div>
      {open && <ToolCallOutput call={open} />}
    </div>
  );
}

type ToolCallOutputProps = {
  call: ToolCall;
};

function ToolCallOutput({ call }: ToolCallOutputProps) {
  return (
    <div className="flex flex-col gap-1">
      <Typography
        as="pre"
        size="xs"
        monospace
        className="border-secondary bg-secondary text-secondary max-h-64 overflow-auto rounded-md border p-2 break-all whitespace-pre-wrap"
      >
        {call.output}
      </Typography>
      {call.truncated && (
        <Typography size="xs" className="text-tertiary">
          The output was cut short before reaching the model.
        </Typography>
      )}
    </div>
  );
}

/** The same, with every output in sight, for a window wide enough. */
export function ToolCallsAside({ calls }: ToolCallsProps) {
  return (
    <div className="flex flex-col gap-4">
      <Typography size="sm" weight="medium" className="text-primary">
        Read from the repository
      </Typography>
      {calls.map(
        (call) =>
          commandOf(call) && (
            <div key={call.id} className="flex flex-col gap-1.5">
              <div className="flex items-start gap-2">
                <Typography
                  as="span"
                  size="xs"
                  monospace
                  className="text-primary min-w-0 flex-1 break-words"
                >
                  {commandOf(call)}
                </Typography>
                {call.isError && (
                  <Tag variant="red" size="xs">
                    Failed
                  </Tag>
                )}
              </div>
              <ToolCallOutput call={call} />
            </div>
          )
      )}
    </div>
  );
}
