import {
  DiscordServerMembersQueryOptions,
  PLAKAR_DISCORD_INVITE,
} from "@plakar-ui/common/api/discord";
import {
  GithubRepoStarsQueryOptions,
  PLAKAR_GITHUB_REPO,
} from "@plakar-ui/common/api/github";
import { type SidebarSlotContext } from "@plakar-ui/common/layouts";
import IllustrationHello from "@plakar-ui/ui/assets/plakar-illustration-hello.svg";
import { Button, Icon, Typography } from "@plakar-ui/ui/components";
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-aria-components";

import { COMMUNITY_URL, DISCORD_URL, GITHUB_URL } from "./links";

const compact = new Intl.NumberFormat("en", {
  notation: "compact",
  maximumFractionDigits: 1,
}).format;

type CommunityBlockProps = {
  context: SidebarSlotContext;
};

export function CommunityBlock({ context }: CommunityBlockProps) {
  return (
    <section className="border-accent-tertiary bg-accent-quaternary overflow-hidden rounded-md border">
      <div className="from-accent to-accent/80 relative overflow-hidden bg-linear-to-r py-2 pr-20 pl-3">
        <Typography size="sm" weight="semibold" className="text-on-brand">
          Plakar community
        </Typography>
        <Typography size="xs" className="text-on-brand">
          Get help, help others
        </Typography>
        <img
          alt=""
          src={IllustrationHello}
          className="absolute top-0 right-2 h-[54px]"
        />
      </div>
      <div className="flex flex-col gap-2 p-2">
        <Button
          variant="primary"
          leftIcon="comments"
          href={COMMUNITY_URL}
          target="_blank"
          onPress={context.onCloseMenu}
          className="w-full"
        >
          Ask the community
        </Button>
        {!context.isOffline && <CommunityLinks />}
        {!context.isAuthenticated && (
          <Typography
            size="xs"
            className="text-tertiary flex items-start justify-center gap-1.5"
          >
            <span className="flex h-4 shrink-0 items-center">
              <Icon type="right-to-bracket" size="sm" />
            </span>
            <span>
              <Link
                href={context.loginHref}
                onPress={context.onCloseMenu}
                className="text-accent hover:text-accent-hover font-medium hover:underline"
              >
                Sign in
              </Link>{" "}
              for community features
            </span>
          </Typography>
        )}
      </div>
    </section>
  );
}

function CommunityLinks() {
  const { data: members } = useQuery({
    ...DiscordServerMembersQueryOptions(PLAKAR_DISCORD_INVITE),
    select: compact,
  });
  const { data: stars } = useQuery({
    ...GithubRepoStarsQueryOptions(PLAKAR_GITHUB_REPO),
    select: compact,
  });

  return (
    <div className="grid grid-cols-2 gap-2">
      <Button
        variant="secondary"
        size="sm"
        leftIcon="discord"
        href={DISCORD_URL}
        target="_blank"
        tooltip="Join the Plakar Discord"
      >
        Join
        {members && <span className="text-tertiary ml-1">{members}</span>}
      </Button>
      <Button
        variant="secondary"
        size="sm"
        leftIcon="github"
        href={GITHUB_URL}
        target="_blank"
        tooltip="Star Plakar on GitHub"
      >
        <span className="inline-flex items-center gap-1">
          <Icon type="star" size="xs" className="text-warning" />
          {stars ?? "Star"}
        </span>
      </Button>
    </div>
  );
}
