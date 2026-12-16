import { rowSelector } from "./row-refs";

type RowHighlightProps = {
  ids: string[];
};

/** Outlines restore points in the page. */
export function RowHighlight({ ids }: RowHighlightProps) {
  const selectors = ids
    .filter((id) => /^[0-9a-f]{64}$/.test(id))
    .map(rowSelector);

  if (selectors.length === 0) {
    return null;
  }
  return (
    <style>{`
      ${selectors.join(",")} {
        outline: 2px solid var(--outline-color-focus);
        outline-offset: -2px;
        border-radius: 8px;
        background-color: color-mix(in oklab, var(--background-color-accent) 8%, transparent);
      }
    `}</style>
  );
}
