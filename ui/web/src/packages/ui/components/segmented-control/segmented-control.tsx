import clsx from "clsx";
import { Key, ToggleButton, ToggleButtonGroup } from "react-aria-components";

import { CountBadge, Icon, IconType, StatusDot, Tooltip, Typography } from "..";
import { useHorizontalScroll } from "../../hooks/use-horizontal-scroll";
import { StatusDotVariant } from "../status-dot/status-dot.constants";

export type SegmentedControlItem = {
  id: string;
  label: string;
  icon?: IconType;
  count?: number;
  dot?: (typeof StatusDotVariant)[number];
  /**
   * Shows a dot of another colour than `dot` before the label. It must be a
   * literal Tailwind class, e.g. "bg-violet-500".
   */
  dotClassName?: string;
};

export type SegmentedControlProps = {
  items: SegmentedControlItem[];
  selectedId: string;
  onSelect: (id: string) => void;
  ariaLabel: string;
  /** Use "md" next to inputs and selects, whose height it then matches. */
  size?: "sm" | "md";
  hideLabels?: boolean;
  isDisabled?: boolean;
  className?: string;
};

/**
 * Single-choice control showing every option at once, one press away each.
 *
 * With hideLabels, a segment keeps its label as its accessible name and shows
 * it in a tooltip.
 */
export function SegmentedControl({
  items,
  selectedId,
  onSelect,
  ariaLabel,
  size = "sm",
  hideLabels = false,
  isDisabled = false,
  className,
}: SegmentedControlProps) {
  const [groupRef, fadeClassName] = useHorizontalScroll<HTMLDivElement>();

  const handleSelectionChange = (keys: Set<Key>) => {
    const [id] = keys;
    if (id !== undefined) {
      onSelect(String(id));
    }
  };

  return (
    // The frame sits outside the group, so the edge fades leave it whole.
    <div
      className={clsx(
        "bg-tertiary inline-flex max-w-full rounded-[9px]",
        className
      )}
    >
      <ToggleButtonGroup
        ref={groupRef}
        aria-label={ariaLabel}
        selectionMode="single"
        disallowEmptySelection
        selectedKeys={[selectedId]}
        onSelectionChange={handleSelectionChange}
        isDisabled={isDisabled}
        className={clsx(
          // Scrolls sideways, without a visible bar, when the segments do not fit.
          "flex min-w-0 flex-1 [scrollbar-width:none] flex-row gap-0.5 overflow-x-auto [&::-webkit-scrollbar]:hidden",
          "p-[3px]",
          fadeClassName
        )}
      >
        {items.map((item) => {
          const isDimmed = item.count === 0 && item.id !== selectedId;

          const segment = (
            <ToggleButton
              key={item.id}
              id={item.id}
              aria-label={hideLabels ? item.label : undefined}
              className={clsx(
                "flex cursor-pointer items-center justify-center whitespace-nowrap",
                "data-focus-visible:outline-focus data-focus-visible:outline-2",
                "data-disabled:text-disable data-disabled:cursor-not-allowed",
                "duration-150 motion-safe:transition-colors",
                // basis-auto, not the default 0: segments still share any spare
                // width, but a long label sets a floor instead of wrapping.
                "flex-1 basis-auto gap-1.5 rounded-[7px] px-2.5",
                size === "md" ? "h-8" : "h-6.5",
                "text-tertiary data-hovered:text-secondary",
                "data-selected:bg-selected data-selected:text-primary data-selected:shadow-[0_0_0_1px_var(--border-color-secondary),0_1px_2px_rgb(15_23_42/0.12)]",
                isDimmed && "opacity-50"
              )}
            >
              <>
                {item.dot ? (
                  <StatusDot variant={item.dot} />
                ) : (
                  item.dotClassName && (
                    <span
                      className={clsx(
                        "inline-block h-2 w-2 shrink-0 rounded-full in-data-disabled:opacity-50",
                        item.dotClassName
                      )}
                    />
                  )
                )}
                {item.icon && <Icon type={item.icon} size="sm" />}
                {!hideLabels && (
                  <Typography as="span" size="sm" weight="medium">
                    {item.label}
                  </Typography>
                )}
                {item.count !== undefined && (
                  <CountBadge>{item.count}</CountBadge>
                )}
              </>
            </ToggleButton>
          );

          if (!hideLabels) {
            return segment;
          }

          return (
            <Tooltip key={item.id} label={item.label}>
              {segment}
            </Tooltip>
          );
        })}
      </ToggleButtonGroup>
    </div>
  );
}
