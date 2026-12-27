// Times and lengths of time, the way people write them.

export const MINUTE = 60_000;
export const HOUR = 60 * MINUTE;
export const DAY = 24 * HOUR;

const UNITS: [string, number][] = [
  ['ms', 1],
  ['s', 1000],
  ['m', MINUTE],
  ['h', HOUR],
];
const WORDS: [string, number][] = [
  ['day', DAY],
  ['hour', HOUR],
  ['minute', MINUTE],
  ['second', 1000],
];

/** Reads Go's 1h30m0s into milliseconds. */
export function fromSpan(span: string): number {
  let ms = 0;
  for (const [, n, unit] of span.matchAll(/([\d.]+)(ms|[smh])/g)) ms += Number(n) * (UNITS.find(([u]) => u === unit)?.[1] ?? 0);
  return ms;
}

/** Writes milliseconds as Go reads them. */
export const toSpan = (ms: number) => `${ms}ms`;

/** 90 seconds, 30 minutes, 7 days: the largest unit that comes out whole. */
export function sayLength(ms: number): string {
  if (ms > 0 && ms < 1000) return `${ms} ms`;
  const [word, size] = WORDS.find(([, s]) => ms >= s && ms % s === 0) ?? ['second', 1000];
  const n = ms / size;
  return `${n} ${word}${n === 1 ? '' : 's'}`;
}

/** "minute", or "90 seconds", to stand after "every". */
export const sayEvery = (ms: number) => sayLength(ms).replace(/^1 /, '');

/** Reads what people type: 90, 90 s, 5 min, 1.5 hours, 7 days. A bare number is seconds. */
export function readLength(text: string): number | null {
  const m = /^([\d.]+)\s*([a-z]*)$/i.exec(text.trim());
  if (!m) return null;
  const unit = (m[2] || 's').toLowerCase().replace(/s$/, '') || 's';
  const size: Record<string, number> = {
    m: MINUTE,
    ms: 1,
    s: 1000,
    sec: 1000,
    second: 1000,
    min: MINUTE,
    minute: MINUTE,
    h: HOUR,
    hr: HOUR,
    hour: HOUR,
    d: DAY,
    day: DAY,
    week: 7 * DAY,
    w: 7 * DAY,
  };
  const by = m[2]?.toLowerCase() === 'ms' ? 1 : size[unit];
  const ms = Number(m[1]) * (by ?? NaN);
  return Number.isFinite(ms) ? Math.round(ms) : null;
}

/** 6 min, 1 h 20 min, 3 days: short, for lists. */
export function brief(ms: number): string {
  const min = Math.max(1, Math.round(ms / MINUTE));
  if (min < 60) return `${min} min`;
  const h = Math.floor(min / 60);
  if (h >= 48) return `${Math.round(h / 24)} days`;
  return min % 60 ? `${h} h ${min % 60} min` : `${h} h`;
}

/** Formats moments in one time zone; an empty zone is the viewer's own. */
export class Clock {
  private readonly parts: Intl.DateTimeFormat;
  constructor(zone: string) {
    this.parts = new Intl.DateTimeFormat('en-GB', {
      timeZone: zone || undefined,
      weekday: 'short',
      day: 'numeric',
      month: 'short',
      year: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
      hourCycle: 'h23',
    });
  }
  private of(at: number) {
    return Object.fromEntries(this.parts.formatToParts(at).map((p) => [p.type, p.value])) as Record<
      'weekday' | 'day' | 'month' | 'year' | 'hour' | 'minute',
      string
    >;
  }
  time(at: number): string {
    const p = this.of(at);
    return `${p.hour}:${p.minute}`;
  }
  /** Sun 21 */
  weekday(at: number): string {
    const p = this.of(at);
    return `${p.weekday} ${p.day}`;
  }
  /** 21 Dec */
  date(at: number): string {
    const p = this.of(at);
    return `${p.day} ${p.month}`;
  }
  /** Today, or Sun 21 Dec */
  day(at: number, now: number): string {
    const p = this.of(at),
      n = this.of(now);
    return p.day === n.day && p.month === n.month && p.year === n.year ? 'Today' : `${p.weekday} ${p.day} ${p.month}`;
  }
  /** Today 14:05, or Sun 21 Dec, 14:05 */
  when(at: number, now: number): string {
    const day = this.day(at, now);
    return day + (day === 'Today' ? ' ' : ', ') + this.time(at);
  }
  /** From 07:00 to 08:30, with the days when they aren't the same. */
  between(from: number, to: number): string {
    const day = this.day(from, to);
    return day === 'Today'
      ? `From ${this.time(from)} to ${this.time(to)}`
      : `From ${day}, ${this.time(from)} to ${this.weekday(to)}, ${this.time(to)}`;
  }
  /** The hour of the day, for placing ticks. */
  hour(at: number): number {
    return Number(this.of(at).hour);
  }
}

/** "14 seconds ago", for something that just happened. */
export function ago(ms: number): string {
  if (ms < 5000) return 'just now';
  if (ms < MINUTE) return `${Math.round(ms / 1000)} seconds ago`;
  if (ms < HOUR) return `${plural(Math.round(ms / MINUTE), 'minute')} ago`;
  if (ms < 2 * DAY) return `${plural(Math.round(ms / HOUR), 'hour')} ago`;
  return `${Math.round(ms / DAY)} days ago`;
}

export const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? '' : 's'}`;
