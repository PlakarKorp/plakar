import {
  Link,
  Markdown,
  MarkdownComponents,
  MarkdownElement,
} from "@plakar-ui/ui/components";
import clsx from "clsx";
import { ComponentProps, Fragment, memo, ReactNode } from "react";
import { Link as AriaLink } from "react-aria-components";

import { useAnswer } from "./answer-context";
import { AnswerTable } from "./answer-table";
import { CommandBlock } from "./command-block";

import { RestorePointRef } from "~/hooks/use-restore-point-refs";

function textOf(
  node?: MarkdownElement | MarkdownElement["children"][number]
): string {
  if (node?.type === "text") {
    return node.value;
  }
  return node?.type === "element" ? node.children.map(textOf).join("") : "";
}

/** Lets a long path break after its slashes rather than inside a name. */
function breakPaths(children: ReactNode) {
  if (typeof children !== "string" || !children.includes("/")) {
    return children;
  }
  return children.split("/").map((part, index) => (
    <Fragment key={index}>
      {index > 0 && (
        <>
          /<wbr />
        </>
      )}
      {part}
    </Fragment>
  ));
}

function InlineCode({ children }: ComponentProps<"code">) {
  const { refs } = useAnswer();
  const ref = typeof children === "string" ? refs.get(children) : undefined;

  if (ref) {
    return (
      <AriaLink
        href={ref.link}
        data-ref={ref.id}
        className="text-accent bg-accent-quaternary data-hovered:bg-accent-tertiary data-focus-visible:outline-focus cursor-pointer rounded px-1.5 py-0.5 font-mono text-[0.9em] font-medium outline-0 data-focus-visible:outline-2"
      >
        {children}
      </AriaLink>
    );
  }
  return (
    <code className="bg-tertiary text-primary rounded px-1 py-0.5 font-mono text-[0.88em]">
      {breakPaths(children)}
    </code>
  );
}

// An answer can repeat what a file of the repository says. Its images are not
// loaded: their address could carry data out.
const COMPONENTS: MarkdownComponents = {
  img: ({ alt }) => <>{alt}</>,
  a: ({ href, children }) =>
    href && /^https?:/i.test(href) ? (
      <Link href={href} target="_blank" rel="noreferrer" className="underline">
        {children}
      </Link>
    ) : (
      <>{children}</>
    ),
  pre: ({ node }) => (
    <CommandBlock command={textOf(node).replace(/\n+$/, "")} />
  ),
  code: InlineCode,
  table: AnswerTable,
  th: ({ style, children }) => <th style={style}>{children}</th>,
  td: ({ node, style, children }) => {
    const text = textOf(node);
    return (
      <td
        style={style}
        className={
          text.length > 24 ? "min-w-44 break-words" : "whitespace-nowrap"
        }
      >
        {breakPaths(children)}
      </td>
    );
  },
};

// Parsed again only when the answer grows, not when the window moves.
const StableMarkdown = memo(Markdown);

/** Writes the known IDs as code, for them to become links. */
function markRefs(content: string, refs: Map<string, RestorePointRef>) {
  return content
    .split(/(```[\s\S]*?(?:```|$)|`[^`]*`)/)
    .map((part, index) =>
      index % 2 === 1
        ? part
        : part.replace(/(?<![\w/-])[0-9a-f]{8}(?![\w/-])/g, (id) =>
            refs.has(id) ? `\`${id}\`` : id
          )
    )
    .join("");
}

type AnswerMarkdownProps = {
  content: string;
};

export function AnswerMarkdown({ content }: AnswerMarkdownProps) {
  const { refs } = useAnswer();

  return (
    <div
      className={clsx(
        "break-words [&_:is(p,li)]:text-[15px] [&_:is(p,li)]:leading-relaxed [&_:is(p,ul,ol)]:max-w-175",
        "[&_p]:text-primary [&_:is(strong,i,del)]:text-[length:inherit]"
      )}
    >
      <StableMarkdown
        size="sm"
        content={markRefs(content, refs)}
        components={COMPONENTS}
      />
    </div>
  );
}
