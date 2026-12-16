import {
  DemoBanner,
  IconButton,
  LoginBanner,
  Logo,
  LogoVariant,
  NavList,
  NavListItemProps,
  Tag,
} from "@plakar-ui/ui/components";
import clsx from "clsx";
import {
  cloneElement,
  ComponentType,
  ReactNode,
  useEffect,
  useState,
} from "react";
import { Link } from "react-aria-components";

import { PLAKAR_DISCORD_INVITE } from "../../api/discord/queries";
import { type EnrichedVersion } from "../../api/enrich";
import { PLAKAR_GITHUB_REPO } from "../../api/github/queries";
import {
  DiscordStats,
  GithubRepo,
  ThemeSwitch,
  VersionLabel,
} from "../../components";
import { useScrollEdges } from "../../hooks/use-scroll-edges";
import { User, UserAvatar } from "./user-avatar";
import { UserMenu } from "./user-menu";

export type SidebarSlotContext = {
  isExpanded: boolean;
  isOffline: boolean;
  isAuthenticated: boolean;
  loginHref?: NavListItemProps["href"];
  onCloseMenu?: () => void;
  onPopoverOpenChange?: (isOpen: boolean) => void;
};

/** Optional sidebar parts. Each one left out keeps the default rendering. */
export type SidebarSlots = {
  /** Replaces the sign-in banner. Shown signed in or not, never in demo mode. */
  banner?: (context: SidebarSlotContext) => ReactNode;
  /** NavList entries rendered before Settings in the bottom navigation. */
  bottomNav?: (context: SidebarSlotContext) => ReactNode;
  /** Hides the Discord and GitHub badges next to the sidebar toggle. */
  hideBadges?: boolean;
  /** Puts the sidebar toggle under the logo instead of the bottom row. */
  toggleOnTop?: boolean;
  /** Rendered between the logo and the entries, e.g. a search button. */
  search?: (context: SidebarSlotContext) => ReactNode;
};

export type ContentProps = {
  navItems: NavListItemProps[];
  subNavItems: NavListItemProps[];
  isExpanded: boolean;
  version: EnrichedVersion;
  /** Called when the version label is pressed, e.g. to show the release notes. */
  onVersionPress?: () => void;
  plan?: string;
  isFloating: boolean;
  canExpand: boolean;
  isDemo?: boolean;
  user: User;
  controls?: React.ReactNode;
  scope?: React.ReactElement<NavigationScopeProps>;
  footer?: React.ReactElement<{ forceClose?: boolean }>;
  /** Logo of the product, defaults to the Plakar logo. */
  logo?: ComponentType<{ variant: LogoVariant; className?: string }>;
  isOffline?: boolean;
  onQuit?: () => void;
  onCloseMenu?: () => void;
  handleToggle?: () => void;
  onPopoverOpenChange?: (isOpen: boolean) => void;
  slots?: SidebarSlots;
};

export type NavigationScopeProps = {
  isCompact?: boolean;
  onOpenChange?: (isOpen: boolean) => void;
};

export function Content({
  navItems,
  subNavItems,
  isExpanded,
  version,
  onVersionPress,
  plan,
  isFloating,
  canExpand,
  isDemo,
  user,
  controls,
  scope,
  footer,
  logo: ProductLogo = Logo,
  isOffline = false,
  onQuit,
  handleToggle,
  onCloseMenu,
  onPopoverOpenChange,
  slots,
}: ContentProps) {
  const logoVariant: LogoVariant = isExpanded ? "full" : "icon";
  const chevronsIcon =
    isExpanded && !isFloating ? "chevrons-left" : "chevrons-right";
  const login = subNavItems.find((item) => item.label === "Login");
  const settings = subNavItems.find((item) => item.label === "Settings");
  const canSignIn = !user.isAuthenticated && !user.isPending;
  const [scrollRef, { isCutTop, isCutBottom }] =
    useScrollEdges<HTMLDivElement>();
  const selectedPath = selectedNavPath(navItems);
  const slotContext: SidebarSlotContext = {
    isExpanded,
    isOffline,
    isAuthenticated: !!user.isAuthenticated,
    loginHref: login?.href,
    onCloseMenu,
    onPopoverOpenChange,
  };
  const toggleOnTop = !!slots?.toggleOnTop;
  const toggle = handleToggle && (
    <IconButton
      aria-label="Toggle sidebar"
      icon={chevronsIcon}
      size="sm"
      variant="tertiary"
      onPress={handleToggle}
      tooltip="Toggle sidebar"
      isDisabled={!canExpand}
      className={clsx(!toggleOnTop && !isExpanded && "w-full text-center")}
    />
  );
  const showBadges = isExpanded && !isOffline && !slots?.hideBadges;
  const banner = slots?.banner
    ? slots.banner(slotContext)
    : !user.isAuthenticated && (
        <LoginBanner href={login?.href} onClick={onCloseMenu} />
      );

  // Keyed on the selected entry, not on every render, so a manual scroll of
  // the list is left alone.
  useEffect(() => {
    scrollRef.current
      ?.querySelector('[aria-current="page"]')
      ?.scrollIntoView({ block: "nearest" });
  }, [scrollRef, selectedPath]);

  const navNodes = navItems.map((item, i) => (
    <NavNodeRenderer
      key={`${item.label}-${i}`}
      nodeKey={`${item.label}-${i}`}
      node={item as NavNode}
      isSidebarExpanded={isExpanded}
      onAction={onCloseMenu}
    />
  ));

  return (
    <div className="flex h-full flex-col gap-4">
      <div className="relative flex shrink-0 items-center justify-between pb-4 pl-[3.5px]">
        <Link href={navItems[0].href}>
          <ProductLogo variant={logoVariant} className="h-[32px]" />
        </Link>
        {isExpanded && (
          <div
            className={clsx("flex flex-col items-end gap-1", plan && "-mb-2")}
          >
            {plan && (
              <Tag variant="brand" radius="sqrt" size="sm">
                <span className="capitalize">{plan}</span> plan
              </Tag>
            )}
            <VersionLabel version={version} channel onPress={onVersionPress} />
          </div>
        )}
        {toggleOnTop && toggle && (
          <div
            className={clsx(
              "absolute bottom-0 flex translate-y-1/2",
              isExpanded ? "right-0" : "inset-x-0 justify-center"
            )}
          >
            {toggle}
          </div>
        )}
      </div>

      {slots?.search?.(slotContext)}

      {/* Only the entries scroll: the logo and the account stay in reach. */}
      <div
        ref={scrollRef}
        className={clsx(
          "scrollbar-hide min-h-0 flex-1 overflow-y-auto overscroll-contain [&_[aria-current=page]]:scroll-my-8",
          isCutTop &&
            isCutBottom &&
            "[mask-image:linear-gradient(to_bottom,transparent,black_2rem,black_calc(100%-2rem),transparent)]",
          isCutTop &&
            !isCutBottom &&
            "[mask-image:linear-gradient(to_bottom,transparent,black_2rem)]",
          !isCutTop &&
            isCutBottom &&
            "[mask-image:linear-gradient(to_top,transparent,black_2rem)]"
        )}
      >
        <NavList aria-label="main navigation">
          {scope ? (
            <NavList.Scope
              heading={cloneElement(scope, {
                isCompact: !isExpanded,
                onOpenChange: onPopoverOpenChange,
              })}
            >
              {navNodes}
            </NavList.Scope>
          ) : (
            navNodes
          )}
        </NavList>
      </div>

      <div className="flex shrink-0 flex-col gap-4">
        {isExpanded && !user.isPending && (
          <>
            {isDemo && user.isAuthenticated && <DemoBanner />}
            {!isDemo && banner}
          </>
        )}

        {footer && cloneElement(footer, { forceClose: !isExpanded })}

        <div className="border-secondary flex flex-col gap-4 border-t pt-4">
          <div className="flex flex-col">
            <ThemeSwitch isCompact={!isExpanded} />

            <NavList aria-label="settings navigation">
              {slots?.bottomNav?.(slotContext)}
              {settings && (
                <NavList.Item
                  icon="gear"
                  label="Settings"
                  href={settings?.href}
                  onAction={onCloseMenu}
                  isSelected={settings?.isSelected}
                  isLoading={settings.isLoading}
                  isDisabled={!user.isAuthenticated}
                  altText={settings.altText}
                  iconNotification={settings.iconNotification}
                />
              )}
              {!user.isAuthenticated && (
                <NavList.Item
                  icon="right-to-bracket"
                  label="Sign in"
                  href={login?.href}
                  onAction={onCloseMenu}
                  isSelected={login?.isSelected}
                />
              )}
              {onQuit && (
                <NavList.Item
                  icon="power-off"
                  label="Quit"
                  onAction={() => {
                    onCloseMenu?.();
                    onQuit();
                  }}
                />
              )}
            </NavList>
          </div>

          <span className="flex min-w-0 items-center justify-between gap-2">
            <UserMenu
              user={user}
              subNavItems={subNavItems}
              isDemo={isDemo}
              showChevron={isExpanded}
              placement="top start"
              onOpenChange={onPopoverOpenChange}
            >
              <UserAvatar user={user} isExpanded={isExpanded} />
            </UserMenu>
            {isExpanded && (canSignIn || controls) && (
              <span className="flex items-center gap-2">
                {canSignIn && (
                  <IconButton
                    icon="right-to-bracket"
                    size="sm"
                    variant="tertiary"
                    tooltip="Sign in"
                    href={login?.href}
                  />
                )}
                {controls}
              </span>
            )}
          </span>

          {(!toggleOnTop || showBadges) && (
            <div className="flex h-[26px] justify-between gap-2">
              {isExpanded && (
                <div className="flex w-full items-center justify-center gap-2 lg:justify-start">
                  {showBadges && (
                    <>
                      <DiscordStats invite={PLAKAR_DISCORD_INVITE} />
                      <GithubRepo repo={PLAKAR_GITHUB_REPO} />
                    </>
                  )}
                </div>
              )}
              {!toggleOnTop && toggle}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

/**
 * Where the selected entry sits in the tree, as its indexes joined. A group is
 * marked selected along with its entry, so only entries count; none while they
 * load, as their placeholders are not marked as the current page.
 */
function selectedNavPath(items: NavNode[]): string | undefined {
  for (const [index, item] of items.entries()) {
    const path = item.subItems?.length
      ? selectedNavPath(item.subItems)
      : item.isSelected && !item.isLoading
        ? ""
        : undefined;
    if (path !== undefined) {
      return path ? `${index}.${path}` : String(index);
    }
  }
  return undefined;
}

type NavNode = NavListItemProps & {
  subItems?: NavNode[];
  isExpandable?: boolean;
};

type NavNodeRendererProps = {
  node: NavNode;
  nodeKey: React.Key;
  isSidebarExpanded: boolean;
  onAction?: () => void;
};

function NavExpandableNode({
  nodeKey,
  node,
  isSidebarExpanded,
  children,
  onAction,
}: {
  nodeKey: React.Key;
  node: Omit<NavNode, "subItems">;
  isSidebarExpanded: boolean;
  children: React.ReactNode;
  onAction?: () => void;
}) {
  const [isItemExpanded, setIsItemExpanded] = useState(node.isSelected);

  const isExpanded = isItemExpanded && isSidebarExpanded;

  return (
    <NavList.Expandable
      key={nodeKey}
      {...node}
      isSelected={node.isSelected && !isExpanded}
      onAction={onAction}
      isExpanded={isExpanded}
      onExpandedChange={setIsItemExpanded}
    >
      {children}
    </NavList.Expandable>
  );
}

function NavNodeRenderer({
  node,
  nodeKey,
  isSidebarExpanded,
  onAction,
}: NavNodeRendererProps) {
  const { subItems, ...rest } = node;

  if (subItems?.length && !rest.isExpandable) {
    return (
      <NavList.Group
        key={nodeKey}
        label={rest.label}
        hideTitle={!isSidebarExpanded}
      >
        {subItems.map((child, i) => (
          <NavNodeRenderer
            key={`${String(nodeKey)}-${i}`}
            nodeKey={`${String(nodeKey)}-${i}`}
            node={child}
            isSidebarExpanded={isSidebarExpanded}
            onAction={onAction}
          />
        ))}
      </NavList.Group>
    );
  }

  if (rest.isExpandable && subItems?.length) {
    return (
      <NavExpandableNode
        nodeKey={nodeKey}
        node={rest}
        isSidebarExpanded={isSidebarExpanded}
      >
        {subItems.map((child, i) => (
          <NavNodeRenderer
            key={`${String(nodeKey)}-${i}`}
            nodeKey={`${String(nodeKey)}-${i}`}
            node={child}
            isSidebarExpanded={isSidebarExpanded}
            onAction={onAction}
          />
        ))}
      </NavExpandableNode>
    );
  }

  // A collapsed sidebar has no room for the text after the label.
  return (
    <NavList.Item
      key={nodeKey}
      {...rest}
      altText={isSidebarExpanded ? rest.altText : undefined}
      onAction={onAction}
    />
  );
}
