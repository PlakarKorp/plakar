import {
  Card,
  EmptyList,
  Icon,
  Skeleton,
  Typography,
} from "@plakar-ui/ui/components";
import { useQuery } from "@tanstack/react-query";

import { repositoryRunsQueryOptions } from "~/api/kloset/queries";
import {
  getRunProblem,
  getRunSubject,
  getRunTypeName,
  RUN_STATUS,
} from "~/components/activity/activity.utils";

const PER_PAGE = 5;

export function CardLatestRuns() {
  const query = useQuery(
    repositoryRunsQueryOptions({
      problems: false,
      pagination: { page: 0, perPage: PER_PAGE },
    })
  );

  return (
    <Card>
      <Card.Header
        title="Latest runs"
        buttonProps={{
          children: "View all",
          href: { to: "/activity" },
          rightIcon: "arrow-up-right",
        }}
      />
      <Card.Content>
        {query.isPending ? (
          <div className="flex flex-col">
            {Array.from({ length: PER_PAGE }, (_, row) => (
              <Skeleton key={row} variant="text" size="sm" className="my-2" />
            ))}
          </div>
        ) : query.isError ? (
          <EmptyList
            size="sm"
            illustrationType="sad"
            title="Unable to load the latest runs"
            description={query.error.message}
            actions={[
              {
                children: "Retry",
                onPress: () => query.refetch(),
                variant: "secondary",
              },
            ]}
          />
        ) : query.data.items.length === 0 ? (
          <EmptyList
            size="sm"
            illustrationType="waving"
            title="No runs yet"
            description="Backups, checks and restores run from this machine appear here."
          />
        ) : (
          <ol>
            {query.data.items.map((run) => {
              const status = RUN_STATUS[run.status];
              return (
                <li
                  key={run.id}
                  className="flex h-8 min-w-0 items-center gap-2.5"
                >
                  <Icon
                    type={status.icon}
                    size="sm"
                    className={status.className}
                  />
                  <span className="sr-only">{status.label}</span>
                  <Typography
                    as="span"
                    size="sm"
                    className="text-primary shrink-0"
                  >
                    {getRunTypeName(run)}
                  </Typography>
                  <Typography
                    as="span"
                    size="sm"
                    className="text-tertiary min-w-0 flex-1 truncate"
                  >
                    {getRunProblem(run) || getRunSubject(run)}
                  </Typography>
                  <Typography
                    as="span"
                    size="xs"
                    className="text-tertiary shrink-0"
                  >
                    {run.timestamp.relativeToNow()}
                  </Typography>
                </li>
              );
            })}
          </ol>
        )}
      </Card.Content>
    </Card>
  );
}
