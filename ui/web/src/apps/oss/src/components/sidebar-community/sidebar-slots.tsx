import { type SidebarSlots } from "@plakar-ui/common/layouts";

import { CommunityBlock } from "./community-block";
import { SupportMenu } from "./support-menu";

export const sidebarSlots: SidebarSlots = {
  banner: (context) => <CommunityBlock context={context} />,
  bottomNav: (context) => <SupportMenu context={context} />,
  hideBadges: true,
  toggleOnTop: true,
};
