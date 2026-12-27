// Sums over stretches of uptime, and the bars drawn from them. Pure, so every case is
// tested.

import type { SpanRow } from '../api/types';
import { DAY, HOUR } from './time';

const UP = 1;
export const DOWN = 2;

export interface Stretch {
  since: number;
  until: number;
  mood: number;
}

/** Every app's stretches, oldest first, by host/app. */
export type Uptime = ReadonlyMap<string, readonly Stretch[]>;

export const keyOf = (host: string, name: string) => `${host}/${name}`;

/** Adds rows to what is known. A stretch that grew replaces its older self. */
export function merge(known: Uptime, rows: SpanRow[]): Uptime {
  const out = new Map(known);
  const fresh = new Map<string, Stretch[]>();
  for (const [host, name, since, until, mood] of rows) {
    const k = keyOf(host, name);
    if (!fresh.has(k)) fresh.set(k, []);
    fresh.get(k)!.push({ since, until, mood });
  }
  for (const [k, list] of fresh) {
    const starts = new Set(list.map((s) => s.since));
    out.set(
      k,
      [...(known.get(k) ?? []).filter((s) => !starts.has(s.since)), ...list].sort((a, b) => a.since - b.since),
    );
  }
  return out;
}

/** How long an app was in a mood between two moments. */
export function spent(list: readonly Stretch[], mood: number, from: number, to: number): number {
  let sum = 0;
  for (const s of list) if (s.mood === mood) sum += Math.max(0, Math.min(s.until, to) - Math.max(s.since, from));
  return sum;
}

/** Percent of the measured time that it was up, or null when nothing was measured. */
export function percentUp(list: readonly Stretch[], from: number, to: number): number | null {
  const up = spent(list, UP, from, to),
    down = spent(list, DOWN, from, to);
  return up + down ? (100 * up) / (up + down) : null;
}

export const sayPercent = (p: number | null) => (p === null ? 'n/a' : p >= 99.995 ? '100%' : `${p.toFixed(p > 99.9 ? 2 : 1)}%`);

/** Separate times it went down between two moments. */
export const outages = (list: readonly Stretch[], from: number, to: number) =>
  list.filter((s) => s.mood === DOWN && s.until > from && s.since < to).length;

export interface Period {
  key: string;
  label: string;
  words: string;
  length: number;
  slots: number;
}

export const PERIODS: Period[] = [
  { key: '24h', label: '24 hours', words: 'the last 24 hours', length: DAY, slots: 96 },
  { key: '7d', label: '7 days', words: 'the last 7 days', length: 7 * DAY, slots: 84 },
  { key: '30d', label: '30 days', words: 'the last 30 days', length: 30 * DAY, slots: 90 },
  { key: '90d', label: '90 days', words: 'the last 90 days', length: 90 * DAY, slots: 90 },
];

/** A period laid out as bars that end now. */
export class Slots {
  readonly count: number;
  readonly width: number;
  constructor(
    readonly period: Period,
    readonly now: number,
  ) {
    this.count = period.slots;
    this.width = period.length / period.slots;
  }
  from(i: number): number {
    return this.now - (this.count - i) * this.width;
  }
  to(i: number): number {
    return this.from(i) + this.width;
  }
  each<T>(f: (i: number) => T): T[] {
    return Array.from({ length: this.count }, (_, i) => f(i));
  }
}

/** One bar as an SVG path, in a box one unit wide per slot and 100 high. */
const bar = (i: number, y: number, h: number) => `M${(i + 0.13).toFixed(2)} ${y.toFixed(1)}h.74v${h.toFixed(1)}h-.74z`;

export interface Bars {
  ok: string;
  down: string;
  none: string;
}

/** The bars of one app: full height, with a red part for the share it was down. */
export function strip(list: readonly Stretch[], slots: Slots): Bars {
  const out: Bars = { ok: '', down: '', none: '' };
  slots.each((i) => {
    const from = slots.from(i),
      to = slots.to(i),
      up = spent(list, UP, from, to),
      down = spent(list, DOWN, from, to);
    if (!up && !down) {
      out.none += bar(i, 0, 100);
    } else if (!down) {
      out.ok += bar(i, 0, 100);
    } else {
      const share = down / (up + down),
        h = share > 0.97 ? 100 : Math.max(52, share * 100); // a short outage must still be seen
      out.down += bar(i, 100 - h, h);
      if (h < 100) out.ok += bar(i, 0, 100 - h);
    }
  });
  return out;
}

/** The bars of many apps together: low and quiet when all is well, taller the more are down. */
export function lane(lists: readonly (readonly Stretch[])[], slots: Slots): Bars & { trouble: boolean[] } {
  const out = { ok: '', down: '', none: '', trouble: [] as boolean[] };
  slots.each((i) => {
    const from = slots.from(i),
      to = slots.to(i);
    const down = lists.filter((l) => spent(l, DOWN, from, to) > 0).length;
    out.trouble.push(down > 0);
    if (down) {
      const h = Math.min(88, 34 + down * 16);
      out.down += bar(i, 100 - h, h);
    } else if (lists.some((l) => spent(l, UP, from, to) > 0)) {
      out.ok += bar(i, 78, 22);
    } else {
      out.none += bar(i, 78, 22);
    }
  });
  return out;
}

/** The bars of a closed group: one height, red wherever any of its apps was down. */
export function together(lists: readonly (readonly Stretch[])[], slots: Slots): Bars {
  const out: Bars = { ok: '', down: '', none: '' };
  slots.each((i) => {
    const any = (mood: number) => lists.some((l) => spent(l, mood, slots.from(i), slots.to(i)) > 0);
    out[any(DOWN) ? 'down' : any(UP) ? 'ok' : 'none'] += bar(i, 0, 100);
  });
  return out;
}

/** Where each run of trouble starts, so that a long problem is one stop. */
export const stops = (trouble: boolean[]) => trouble.flatMap((bad, i) => (bad && !trouble[i - 1] ? [i] : []));

/** How far apart the ticks under the timeline are. */
export const tickEvery = (period: Period) => ({ '24h': 4 * HOUR, '7d': DAY, '30d': 5 * DAY, '90d': 15 * DAY })[period.key] ?? DAY;
