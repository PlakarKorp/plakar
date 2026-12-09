import { useElementSize } from "@plakar-ui/common/hooks";
import { Button } from "@plakar-ui/ui/components";
import clsx from "clsx";
import { PropsWithChildren } from "react";

import { useAnswer } from "./answer-context";

/** A table that scrolls inside itself, and can ask for a wider window. */
export function AnswerTable({ children }: PropsWithChildren) {
  const { onFitTable } = useAnswer();
  const scroller = useElementSize<HTMLDivElement>();
  const table = useElementSize<HTMLTableElement>();
  const missing = Math.ceil(table.width - scroller.width);
  const isCut = missing > 1;

  return (
    <div className="border-secondary shrink-0 overflow-hidden rounded-lg border">
      <div
        ref={scroller.ref}
        className="overflow-x-auto [scrollbar-width:thin]"
      >
        <table
          ref={table.ref}
          className={clsx(
            "text-primary w-full border-collapse text-left text-sm",
            "[&_tr]:border-secondary [&_tbody_tr]:border-t",
            "[&_td]:bg-primary [&_tr:hover>td]:bg-primary-hover [&_td]:px-3 [&_td]:py-2 [&_td]:align-top",
            "[&_th]:bg-secondary [&_th]:text-tertiary [&_th]:px-3 [&_th]:py-2 [&_th]:text-xs [&_th]:font-medium [&_th]:whitespace-nowrap",
            isCut && [
              "[&_:is(td,th):first-child]:border-secondary [&_:is(td,th):first-child]:sticky",
              "[&_:is(td,th):first-child]:left-0 [&_:is(td,th):first-child]:z-1 [&_:is(td,th):first-child]:border-r",
            ]
          )}
        >
          {children}
        </table>
      </div>
      {isCut && onFitTable && (
        <div className="border-secondary flex justify-center border-t p-1">
          <Button
            variant="accent-quaternary"
            size="sm"
            leftIcon="right-left"
            onPress={() => onFitTable(missing)}
          >
            Fit the window to the table
          </Button>
        </div>
      )}
    </div>
  );
}
