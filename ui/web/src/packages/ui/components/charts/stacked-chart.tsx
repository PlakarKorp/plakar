import {
  Area,
  Bar,
  CartesianGrid,
  ComposedChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";

export type StackedChartSeries = {
  name: string;
  /** Any CSS color, such as `var(--background-color-chart-1)`. */
  color: string;
  /** One value per label, null where there is nothing to draw. */
  values: (number | null)[];
};

type StackedChartProps = {
  variant: "area" | "bar";
  ariaLabel: string;
  /** Names each point on the axis. */
  labels: string[];
  /** Names each point in the tooltip, the axis label when unset. */
  tooltipLabels?: string[];
  /** Drawn from the bottom up. */
  series: StackedChartSeries[];
  formatValue: (value: number) => string;
  allowDecimals?: boolean;
};

/** Series stacked over time. It fills its parent, which must have a height. */
export function StackedChart({
  variant,
  ariaLabel,
  labels,
  tooltipLabels = labels,
  series,
  formatValue,
  allowDecimals = true,
}: StackedChartProps) {
  const data = labels.map((_, index) => ({
    index,
    values: series.map((s) => s.values[index]),
  }));

  return (
    <div role="group" aria-label={ariaLabel} className="h-full w-full">
      <ResponsiveContainer width="100%" height="100%">
        <ComposedChart
          data={data}
          margin={{ top: 8, right: 8, bottom: 0, left: 0 }}
        >
          <CartesianGrid
            stroke="var(--border-color-secondary)"
            vertical={false}
          />
          <XAxis
            dataKey="index"
            tickFormatter={(index: number) => labels[index]}
            tick={{ fill: "var(--text-color-tertiary)", fontSize: 12 }}
            tickLine={false}
            axisLine={{ stroke: "var(--border-color-secondary)" }}
            minTickGap={24}
          />
          <YAxis
            width="auto"
            tickFormatter={formatValue}
            tick={{ fill: "var(--text-color-tertiary)", fontSize: 12 }}
            tickLine={false}
            axisLine={false}
            allowDecimals={allowDecimals}
            niceTicks="snap125"
          />
          <Tooltip
            // Keep the order of the series, and wrap long names on small screens.
            itemSorter="dataKey"
            wrapperStyle={{ maxWidth: "75%", zIndex: 1 }}
            contentStyle={{ whiteSpace: "normal", overflowWrap: "anywhere" }}
            wrapperClassName="!bg-overlay rounded-lg shadow-lg border !border-secondary text-sm"
            cursor={
              variant === "bar"
                ? { fill: "var(--background-color-tertiary)" }
                : { stroke: "var(--text-color-quaternary)" }
            }
            labelFormatter={(index) => tooltipLabels[Number(index)]}
            formatter={(value) =>
              typeof value === "number" ? formatValue(value) : String(value)
            }
            itemStyle={{ color: "var(--text-color-primary)" }}
          />
          {series.map((s, i) =>
            variant === "area" ? (
              <Area
                key={i}
                name={s.name}
                dataKey={`values.${i}`}
                stackId="stack"
                type="linear"
                stroke={s.color}
                strokeWidth={2}
                fill={s.color}
                fillOpacity={0.2}
                isAnimationActive={false}
              />
            ) : (
              <Bar
                key={i}
                name={s.name}
                dataKey={`values.${i}`}
                stackId="stack"
                fill={s.color}
                stroke="var(--background-color-primary)"
                strokeWidth={1}
                maxBarSize={24}
                isAnimationActive={false}
              />
            )
          )}
        </ComposedChart>
      </ResponsiveContainer>
    </div>
  );
}
