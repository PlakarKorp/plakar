import remarkGfm from "remark-gfm";
import remarkParse from "remark-parse";
import { unified } from "unified";

const parser = unified().use(remarkParse).use(remarkGfm);

type Block = ReturnType<typeof parser.parse>["children"][number];

// Models often write a title as a line of bold text.
function isTitle(block: Block) {
  return (
    block.type === "heading" ||
    (block.type === "paragraph" &&
      block.children.length === 1 &&
      block.children[0].type === "strong")
  );
}

/**
 * Cuts a document into the points it makes, each a part of the source. A title
 * opens a point. A table is a point of its own, with the sentence that leads
 * to it. Lists and code stay with the text before them.
 */
export function splitMarkdown(content: string): string[] {
  const points: Block[][] = [];
  let point: Block[] = [];
  const close = () => {
    if (point.length > 0) {
      points.push(point);
    }
    point = [];
  };

  for (const block of parser.parse(content).children) {
    const bodyLength = point.filter((other) => !isTitle(other)).length;
    if (
      bodyLength > (block.type === "table" ? 1 : 0) &&
      (isTitle(block) ||
        ["thematicBreak", "table", "paragraph"].includes(block.type))
    ) {
      close();
    }
    if (block.type === "thematicBreak") {
      continue;
    }
    point.push(block);
    if (block.type === "table") {
      close();
    }
  }
  close();

  return points.map((blocks) =>
    content.slice(
      blocks[0].position?.start.offset,
      blocks[blocks.length - 1].position?.end.offset
    )
  );
}
