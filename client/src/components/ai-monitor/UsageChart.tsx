import { useState } from 'react';

import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { formatTokens, type UsageDay } from '@/lib/claudeUsage';
import DailyBars, { shortDate } from './DailyBars';
import { formatCount } from './format';

type Metric = 'total' | 'output' | 'prompts';

const METRICS: { id: Metric; label: string; unit: string; format: (n: number) => string }[] = [
  { id: 'total', label: 'Total', unit: 'tokens', format: formatTokens },
  { id: 'output', label: 'Output', unit: 'output tokens', format: formatTokens },
  { id: 'prompts', label: 'Prompts', unit: 'prompts sent', format: formatCount },
];

/** Daily token and prompt bars with a metric switch. */
export default function UsageChart({ days }: { days: UsageDay[] }) {
  const [metricId, setMetricId] = useState<Metric>('total');
  const metric = METRICS.find((m) => m.id === metricId)!;
  const values = days.map((d) => d[metric.id]);
  const total = values.reduce((a, b) => a + b, 0);
  const activeDays = values.filter((v) => v > 0).length;
  const peak = values.indexOf(Math.max(...values));

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <div className="text-2xl font-bold tracking-tight">{metric.format(total)}</div>
          <div className="text-muted-foreground text-xs">
            {metric.unit} in {days.length} days · {activeDays} active {activeDays === 1 ? 'day' : 'days'}
            {total > 0 && ` · peak ${metric.format(values[peak])} on ${shortDate(days[peak].date)}`}
          </div>
        </div>
        <Tabs value={metricId} onValueChange={(v) => setMetricId(v as Metric)}>
          <TabsList>
            {METRICS.map((m) => (
              <TabsTrigger key={m.id} value={m.id} className="px-3 text-xs">
                {m.label}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      </div>

      <DailyBars
        dates={days.map((d) => d.date)}
        values={values}
        label={`Daily ${metric.unit}, last ${days.length} days`}
        tooltip={(i) => (
          <>
            <div>{formatTokens(days[i].total)} total tokens</div>
            <div>{formatTokens(days[i].output)} output tokens</div>
            <div>{formatCount(days[i].prompts)} prompts</div>
          </>
        )}
      />

      {/* A table ignores the sr-only height and would stretch the page, so a wrapper carries it. */}
      <div className="sr-only">
        <table>
          <caption>Daily Claude usage, last {days.length} days</caption>
          <thead>
            <tr>
              <th>Date</th>
              <th>Total tokens</th>
              <th>Output tokens</th>
              <th>Prompts</th>
            </tr>
          </thead>
          <tbody>
            {days.map((d) => (
              <tr key={d.date}>
                <td>{d.date}</td>
                <td>{d.total}</td>
                <td>{d.output}</td>
                <td>{d.prompts}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
