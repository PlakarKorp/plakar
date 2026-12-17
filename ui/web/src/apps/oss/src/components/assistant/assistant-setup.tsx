import { Link, Typography } from "@plakar-ui/ui/components";
import { useState } from "react";
import { Radio, RadioGroup } from "react-aria-components";

import { ASSISTANT_DOC_URL, PROVIDERS } from "./assistant.constants";
import { CommandBlock } from "./command-block";

/** Tells how to start the UI with a model: it cannot be done from here. */
export function AssistantSetup() {
  const [providerId, setProviderId] = useState(PROVIDERS[0].id);
  const provider =
    PROVIDERS.find(({ id }) => id === providerId) ?? PROVIDERS[0];
  const command = [
    ...Object.entries(provider.env).map(
      ([name, value]) => `${name}="${value}" \\`
    ),
    "plakar ui",
  ].join("\n");

  return (
    <div className="flex min-h-0 flex-1 flex-col @min-[520px]/assistant:flex-row">
      <RadioGroup
        aria-label="Provider"
        value={providerId}
        onChange={setProviderId}
        className="border-secondary bg-secondary flex shrink-0 flex-wrap gap-1 border-b p-2.5 @min-[520px]/assistant:w-40 @min-[520px]/assistant:flex-col @min-[520px]/assistant:flex-nowrap @min-[520px]/assistant:border-r @min-[520px]/assistant:border-b-0"
      >
        {PROVIDERS.map(({ id, name, recipient }) => (
          <Radio
            key={id}
            value={id}
            className="data-selected:bg-accent-tertiary data-hovered:not-data-selected:bg-tertiary data-focus-visible:outline-focus cursor-pointer rounded-lg px-2.5 py-1.5 outline-0 data-focus-visible:outline-2"
          >
            <Typography size="sm" weight="medium" className="text-primary">
              {name}
            </Typography>
            <Typography
              size="xs"
              className="text-tertiary hidden @min-[520px]/assistant:block"
            >
              {recipient ? "Hosted" : "On this machine"}
            </Typography>
          </Radio>
        ))}
      </RadioGroup>

      <div className="flex min-w-0 flex-1 flex-col gap-4 overflow-y-auto p-5">
        <div className="flex flex-col gap-1.5">
          <Typography
            as="h2"
            variant="heading"
            size="sm"
            weight="medium"
            className="text-primary"
          >
            I need a model to answer
          </Typography>
          <Typography size="sm" className="text-secondary">
            This page cannot turn me on. Stop the Plakar UI, then start it again
            with these variables in front of your usual command.
          </Typography>
        </div>
        <CommandBlock command={command} />
        <Typography size="sm" className="text-secondary">
          {provider.recipient
            ? `When you send a message, the metadata and the file contents it needs are sent to ${provider.recipient}. Anyone who can reach this UI can use your key.`
            : "Nothing leaves this machine."}
        </Typography>
        <Typography size="sm">
          <Link href={ASSISTANT_DOC_URL} target="_blank">
            Read the documentation
          </Link>
        </Typography>
      </div>
    </div>
  );
}
