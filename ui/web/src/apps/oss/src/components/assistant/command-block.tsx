import { CopyButton, Typography } from "@plakar-ui/ui/components";

type CommandBlockProps = {
  command: string;
};

export function CommandBlock({ command }: CommandBlockProps) {
  return (
    <div className="bg-terminal text-terminal-secondary relative rounded-lg py-3 pr-12 pl-4">
      <Typography
        as="pre"
        size="sm"
        monospace
        className="leading-6 break-words whitespace-pre-wrap"
      >
        {command}
      </Typography>
      <CopyButton
        tooltip="Copy"
        content={command}
        className="data-hovered:bg-terminal-hover! text-terminal-secondary! absolute! top-2 right-2"
      />
    </div>
  );
}
