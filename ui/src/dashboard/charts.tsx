// What an app uses, or how fast it answers, over the period that is shown.

import type { JSX } from 'preact';
import { useEffect, useState } from 'preact/hooks';
import { api } from '../api/client';
import type { App } from '../api/types';
import { updated } from '../lib/live';
import { HOUR } from '../lib/time';
import { say } from '../parts/controls';
import { period } from './state';

const W = 300,
  H = 56;
const HIGH = 90; // percent of its memory limit that is worth a red line
const BREAK = 3; // points missing in a row before the line stops

type Row = [number, number, number];

export function Charts({ app }: { app: App }): JSX.Element | null {
  const [rows, setRows] = useState<Row[]>([]),
    hours = period.value.length / HOUR,
    minute = Math.floor(updated.value / 60_000);
  useEffect(() => {
    let here = true;
    api.metrics(app.host, app.name, hours).then(
      (r) => here && setRows(r),
      (e: Error) => here && say(e.message),
    );
    return () => {
      here = false;
    };
  }, [app.host, app.name, hours, minute]);
  if (rows.length < 2) return <p class="mute small">Charts appear once there is an hour or so to draw.</p>;
  if (app.kind)
    return (
      <Chart title="Time to answer" points={rows.map((r) => [r[0], r[1]])} say={(v) => `${v < 10 ? v.toFixed(1) : Math.round(v)} ms`} />
    );
  return (
    <>
      <Chart title="Memory" points={rows.map((r) => [r[0], r[1]])} say={(v) => `${Math.round(v)}% of its limit`} high={HIGH} />
      <Chart
        title="Processor"
        points={rows.filter((r) => r[2] >= 0).map((r) => [r[0], r[2]])}
        say={(v) => `${v < 10 ? v.toFixed(1) : Math.round(v)}% of a core`}
      />
    </>
  );
}

function Chart(p: { title: string; points: [number, number][]; say: (v: number) => string; high?: number }): JSX.Element | null {
  const last = p.points.at(-1);
  if (!last) return null;
  const now = Date.now(),
    start = now - period.value.length,
    top = Math.max(...p.points.map(([, v]) => v), 0.001) * 1.12;
  const step = period.value.length / 90,
    red = p.high !== undefined && last[1] > p.high,
    colour = red ? 'var(--down)' : 'var(--up)';
  // a gap in the measurements is a gap in the line
  const runs: [number, number][][] = [];
  p.points.forEach(([at, v], i) => {
    const before = p.points[i - 1];
    if (!before || at - before[0] > BREAK * step) runs.push([]);
    runs.at(-1)!.push([((at - start) / period.value.length) * W, H - 2 - (v / top) * (H - 6)]);
  });
  const line = (r: [number, number][]) => r.map(([x, y]) => `${x.toFixed(1)},${y.toFixed(1)}`).join(' ');
  return (
    <div class="chart">
      <div class="row">
        <h3>{p.title}</h3>
        <span class={red ? 'note bad' : 'mute small'}>{p.say(last[1])}</span>
      </div>
      <svg
        viewBox={`0 0 ${W} ${H}`}
        height={H}
        preserveAspectRatio="none"
        role="img"
        aria-label={`${p.title} over ${period.value.words}, now ${p.say(last[1])}`}
      >
        {runs.map((r, i) => (
          <g key={i}>
            <polygon points={`${r[0]![0].toFixed(1)},${H} ${line(r)} ${r.at(-1)![0].toFixed(1)},${H}`} fill={colour} opacity=".16" />
            <polyline points={line(r)} fill="none" stroke={colour} stroke-width="2" vector-effect="non-scaling-stroke" />
          </g>
        ))}
      </svg>
    </div>
  );
}
