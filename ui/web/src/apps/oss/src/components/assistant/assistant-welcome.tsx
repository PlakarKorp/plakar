import { Icon, Typography } from "@plakar-ui/ui/components";
import { ReactNode } from "react";
import { Button } from "react-aria-components";

type AssistantWelcomeProps = {
  pageLabel: ReactNode;
  suggestions: readonly string[];
  onSend: (text: string) => void;
};

export function AssistantWelcome({
  pageLabel,
  suggestions,
  onSend,
}: AssistantWelcomeProps) {
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-6 overflow-y-auto px-5 py-6">
      <div className="flex flex-col gap-1.5">
        <Typography
          as="h2"
          variant="heading"
          size="sm"
          weight="medium"
          className="text-primary"
        >
          Hi, I am Nestor
        </Typography>
        <Typography className="text-secondary text-[15px]! leading-relaxed">
          Ask me about your restore points. I read them to answer, but I cannot
          change them.
        </Typography>
      </div>
      <div className="flex flex-col gap-2">
        <Typography size="sm" className="text-tertiary">
          Suggested on {pageLabel}
        </Typography>
        <div className="grid gap-2.5 @min-[520px]/assistant:grid-cols-3">
          {suggestions.map((suggestion) => (
            <Button
              key={suggestion}
              onPress={() => onSend(suggestion)}
              className="group border-secondary bg-primary data-hovered:border-accent data-focus-visible:outline-focus flex cursor-pointer justify-between gap-3 rounded-lg border p-3.5 text-left outline-0 data-focus-visible:outline-2 @min-[520px]/assistant:min-h-28 @min-[520px]/assistant:flex-col"
            >
              <Typography
                as="span"
                className="text-primary text-[15px]! leading-snug"
              >
                {suggestion}
              </Typography>
              <Icon
                type="arrow-right"
                size="sm"
                className="text-quaternary group-data-hovered:text-accent shrink-0"
              />
            </Button>
          ))}
        </div>
      </div>
    </div>
  );
}
