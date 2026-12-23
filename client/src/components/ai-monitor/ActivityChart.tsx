import { useState } from 'react';

import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import DailyBars, { shortDate } from './DailyBars';
import { formatBytes, formatCount } from './format';
import type { DayStat } from './types';

type Metric = 'sessionsStarted' | 'filesCreated' | 'bytesCreated';

const METRICS: { id: Metric; label: string; unit: string; format: (n: number) => string }[] = [
  { id: 'sessionsStarted', label: 'Sessions', unit: 'sessions started', format: formatCount },
  { id: 'filesCreated', label: 'Files', unit: 'files created', format: formatCount },
  { id: 'bytesCreated', label: 'Data', unit: 'written', format: (n) => formatBytes(n) },
];

/** 30-day daily bar chart with a metric switch and per-bar hover tooltip. */
export default function ActivityChart({ days, showSessions }: { days: DayStat[]; showSessions: boolean }) {
  const metrics = showSessions ? METRICS : METRICS.slice(1);
  const [metricId, setMetricId] = useState<Metric>(metrics[0].id);
  const metric = metrics.find((m) => m.id === metricId) ?? metrics[0];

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
            {metric.unit} in 30 days · {activeDays} active days
            {total > 0 && ` · peak ${metric.format(values[peak])} on ${shortDate(days[peak].date)}`}
          </div>
        </div>
        <Tabs value={metric.id} onValueChange={(v) => setMetricId(v as Metric)}>
          <TabsList>
            {metrics.map((m) => (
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
        label={`Daily ${metric.unit}, last 30 days`}
        tooltip={(i) => (
          <>
            {showSessions && <div>{formatCount(days[i].sessionsStarted)} sessions</div>}
            <div>{formatCount(days[i].filesCreated)} files</div>
            <div>{formatBytes(days[i].bytesCreated)}</div>
          </>
        )}
      />

      {/* A table ignores the sr-only height and would stretch the page, so a wrapper carries it. */}
      <div className="sr-only">
        <table>
          <caption>Daily activity, last 30 days</caption>
          <thead>
            <tr>
              <th>Date</th>
              {showSessions && <th>Sessions</th>}
              <th>Files</th>
              <th>Bytes</th>
            </tr>
          </thead>
          <tbody>
            {days.map((d) => (
              <tr key={d.date}>
                <td>{d.date}</td>
                {showSessions && <td>{d.sessionsStarted}</td>}
                <td>{d.filesCreated}</td>
                <td>{d.bytesCreated}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
