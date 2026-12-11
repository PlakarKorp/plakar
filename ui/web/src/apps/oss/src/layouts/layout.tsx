import { type EnrichedVersion } from "@plakar-ui/common/api/enrich";
import { useCurrentRoute } from "@plakar-ui/common/hooks";
import {
  Layout as CommonLayout,
  SidePanelProvider,
} from "@plakar-ui/common/layouts";
import { useQuery } from "@tanstack/react-query";
import { PropsWithChildren, useMemo, useState } from "react";

import { NAV_ITEMS, SUB_NAV_ITEMS } from "./layout.constants";

import { getAccountMeQueryOptions } from "~/api/account/queries";
import { getApiInfoQueryOptions } from "~/api/info/queries";
import { useQuit } from "~/api/quit/mutations";
import { Assistant } from "~/components/assistant/assistant";
import { FloatingDemoButton } from "~/components/floating-button/floating-demo-button";
import { KlosetDescription } from "~/components/kloset-description/kloset-description";
import { NotificationsDrawer } from "~/components/notifications/drawer";
import { NotificationsIcon } from "~/components/notifications/icon";
import { QuitDialog } from "~/components/quit/quit-dialog";
import { StoppedScreen } from "~/components/quit/stopped-screen";
import { sidebarSlots } from "~/components/sidebar-community/sidebar-slots";
import { useApi } from "~/hooks/use-api";
import { NESTOR_SIZE, useAssistantWindow } from "~/hooks/use-assistant-window";
import { useNotificationToast } from "~/hooks/use-notification-toast";

type LayoutProps = PropsWithChildren<{
  repository: string;
  version: EnrichedVersion;
  canQuit?: boolean;
}>;

export function Layout({
  repository,
  version,
  canQuit = false,
  children,
}: LayoutProps) {
  const quit = useQuit();
  const [isQuitDialogOpen, setIsQuitDialogOpen] = useState(false);

  const handleQuitDialogOpenChange = (isOpen: boolean) => {
    setIsQuitDialogOpen(isOpen);
    if (!isOpen) {
      quit.reset();
    }
  };

  // Unmount everything: the queries would poll a dead server.
  if (quit.isSuccess) {
    return <StoppedScreen />;
  }

  return (
    <>
      <Shell
        repository={repository}
        version={version}
        onQuit={canQuit ? () => setIsQuitDialogOpen(true) : undefined}
      >
        {children}
      </Shell>

      <QuitDialog
        isOpen={isQuitDialogOpen}
        onOpenChange={handleQuitDialogOpenChange}
        onConfirm={() => quit.mutate()}
        isPending={quit.isPending}
        error={quit.error?.message}
      />
    </>
  );
}

type ShellProps = PropsWithChildren<{
  repository: string;
  version: EnrichedVersion;
  onQuit?: () => void;
}>;

function Shell({ repository, version, onQuit, children }: ShellProps) {
  const [open, setOpen] = useState(false);
  const assistant = useAssistantWindow();

  useApi();
  useNotificationToast(repository);
  const query = useQuery(getAccountMeQueryOptions());
  const { data: { demo_mode } = {} } = useQuery(getApiInfoQueryOptions());

  const currentRoute = useCurrentRoute(
    [...NAV_ITEMS, ...SUB_NAV_ITEMS].map((item) => String(item.href?.to))
  );

  const navItems = useMemo(
    () =>
      NAV_ITEMS.map((item) => ({
        ...item,
        isSelected: currentRoute === item.href?.to,
      })),
    [currentRoute]
  );
  const subNavItems = useMemo(
    () =>
      SUB_NAV_ITEMS.map((item) => ({
        ...item,
        isSelected: currentRoute === item.href?.to,
      })),
    [currentRoute]
  );

  // Beside Nestor when he looks from his corner, above him when he stands, and
  // out of the docked chat.
  const demoButton = assistant.pageInset
    ? { right: assistant.pageInset + 32, rise: 8 }
    : assistant.isOpen
      ? { right: 32, rise: NESTOR_SIZE + 14 }
      : { right: NESTOR_SIZE, rise: 8 };

  return (
    <SidePanelProvider>
      <CommonLayout
        navItems={navItems}
        subNavItems={subNavItems}
        user={{
          name: query.data?.name,
          avatarUrl: query.data?.avatar_url,
          isPending: query.isPending,
          isAuthenticated: !!query.data,
        }}
        version={version}
        controls={
          <NotificationsIcon
            repository={repository}
            onPress={() => setOpen((prev) => !prev)}
          />
        }
        footer={<KlosetDescription />}
        isDemo={demo_mode}
        onQuit={onQuit}
        slots={sidebarSlots}
        isFolded={assistant.foldsSidebar}
      >
        {/* A docked chat narrows the page, not the screen: what depends on
            the room left asks this container. */}
        <div
          ref={assistant.pageRef}
          className="@container/page relative h-full transition-[margin] duration-280 ease-out motion-reduce:transition-none"
          style={{ marginRight: assistant.pageInset }}
        >
          {children}
        </div>
      </CommonLayout>

      <NotificationsDrawer
        open={open}
        setOpen={setOpen}
        repository={repository}
      />

      <Assistant view={assistant} />

      {demo_mode && !(assistant.isOpen && assistant.mode === "small") && (
        <FloatingDemoButton
          bottom={`calc(var(--page-floor) + ${demoButton.rise}px)`}
          right={`${demoButton.right}px`}
        />
      )}
    </SidePanelProvider>
  );
}
