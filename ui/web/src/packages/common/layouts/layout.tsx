import { PropsWithChildren, ReactNode } from "react";

import { Navigation, NavigationProps } from "./navigation";

type LayoutProps = PropsWithChildren<
  NavigationProps & {
    /** A bar above the page, from the large breakpoint up. */
    topBar?: ReactNode;
    /** A bar under the page, from the large breakpoint up. */
    statusBar?: ReactNode;
  }
>;

export function Layout({
  children,
  topBar,
  statusBar,
  ...navigationProps
}: LayoutProps) {
  return (
    <div className="relative flex h-full min-h-0 flex-col overflow-clip lg:flex-row">
      <Navigation {...navigationProps} />
      {topBar || statusBar ? (
        <div className="flex h-full min-h-0 min-w-0 flex-1 flex-col">
          {topBar && <div className="hidden shrink-0 lg:block">{topBar}</div>}
          <main className="relative min-h-0 min-w-0 flex-1">{children}</main>
          {statusBar && (
            <div className="hidden shrink-0 lg:block">{statusBar}</div>
          )}
        </div>
      ) : (
        <main className="relative h-full min-h-0 min-w-0 flex-1">
          {children}
        </main>
      )}
    </div>
  );
}
