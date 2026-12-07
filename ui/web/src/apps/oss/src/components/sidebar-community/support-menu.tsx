import { type SidebarSlotContext } from "@plakar-ui/common/layouts";
import { Icon, Menu, NavList, Typography } from "@plakar-ui/ui/components";
import { useState } from "react";
import { MenuTrigger, Popover } from "react-aria-components";

import { COMMUNITY_URL, ISSUE_URL } from "./links";

type SupportMenuProps = {
  context: SidebarSlotContext;
};

export function SupportMenu({ context }: SupportMenuProps) {
  const [isOpen, setIsOpen] = useState(false);

  const handleOpenChange = (open: boolean) => {
    setIsOpen(open);
    context.onPopoverOpenChange?.(open);
  };

  return (
    <MenuTrigger isOpen={isOpen} onOpenChange={handleOpenChange}>
      <NavList.Item
        icon="circle-question"
        label="Support"
        isSelected={isOpen}
        altText={
          context.isExpanded && (
            <Icon type="chevron-right" size="sm" className="align-middle" />
          )
        }
      />
      <Popover placement="end bottom" offset={12} className="w-72">
        <Menu
          aria-label="Support"
          onAction={context.onCloseMenu}
          header={
            <div className="border-secondary border-b px-2 pt-1 pb-2">
              <Typography size="sm" weight="medium">
                How can we help?
              </Typography>
            </div>
          }
        >
          <Menu.Item
            id="community"
            leftIcon="comments"
            label="Ask the community"
            description="Best for questions and help"
            rightIcon="arrow-up-right"
            href={COMMUNITY_URL}
            target="_blank"
          />
          <Menu.Item
            id="issue"
            leftIcon="bug"
            label="Report an issue"
            description="Best for bugs and tracking"
            rightIcon="arrow-up-right"
            href={ISSUE_URL}
            target="_blank"
          />
        </Menu>
      </Popover>
    </MenuTrigger>
  );
}
