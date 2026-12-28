import clsx from "clsx";
import { useRef, useState } from "react";

import { useBreakpoint } from "../../hooks";
import { useForceCollapse } from "../../hooks/use-force-collapse";
import { Content, ContentProps } from "./content";
import { Header } from "./mobile/header";

export type NavigationProps = Pick<
  ContentProps,
  | "navItems"
  | "subNavItems"
  | "user"
  | "version"
  | "onVersionPress"
  | "plan"
  | "isDemo"
  | "controls"
  | "scope"
  | "search"
  | "footer"
  | "logo"
  | "isOffline"
  | "onQuit"
  | "slots"
> & {
  /** Folds the sidebar, whatever the user chose, to leave room to the page. */
  isFolded?: boolean;
};

export function Navigation({
  isFolded = false,
  ...contentProps
}: NavigationProps) {
  const { isLgUp, isXlUp } = useBreakpoint();
  const forceCollapse = useForceCollapse() || isFolded;

  const [shouldExpand, setShouldExpand] = useState(true);
  const [shouldHoverExpand, setShouldHoverExpand] = useState(false);
  const isPopoverOpenRef = useRef(false);

  if (!isLgUp) {
    return <Header {...contentProps} />;
  }

  const canExpand = !forceCollapse && isXlUp;
  const isPinned = shouldExpand && canExpand;
  const isExpanded = isPinned || shouldHoverExpand;
  const isFloating = shouldHoverExpand && !isPinned;
  const isAnimated = !forceCollapse;

  const handleMouseEnter = () => {
    setShouldHoverExpand(true);
  };
  const handleMouseLeave = () => {
    if (isPopoverOpenRef.current) return;
    setShouldHoverExpand(false);
  };
  const handlePopoverOpenChange = (isOpen: boolean) => {
    isPopoverOpenRef.current = isOpen;
  };
  const handleToggle = () => {
    setShouldExpand((prev) => !prev);
    setShouldHoverExpand(false);
  };

  return (
    <>
      <aside
        className={clsx(
          "border-secondary absolute z-50 h-full overflow-hidden border-r p-4",
          isExpanded ? "w-70" : "w-18",
          isFloating ? "bg-overlay shadow-xl" : "bg-shell"
        )}
        onMouseEnter={handleMouseEnter}
        onMouseLeave={handleMouseLeave}
      >
        <Content
          {...contentProps}
          isExpanded={isExpanded}
          isFloating={isFloating}
          canExpand={canExpand}
          handleToggle={handleToggle}
          onPopoverOpenChange={handlePopoverOpenChange}
        />
      </aside>
      <div
        className={clsx(
          "h-full",
          isExpanded && !isFloating ? "w-70" : "w-18",
          isAnimated && "transition-[width] duration-150 ease-out"
        )}
      />
    </>
  );
}
export type {
  NavigationScopeProps,
  NavigationSearchProps,
  SidebarSlotContext,
  SidebarSlots,
} from "./content";
