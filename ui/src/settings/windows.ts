// Maintenance windows: the form for each kind of schedule, and what one says.

import type { Settings, Window } from '../api/types';
import { brief, type Clock, MINUTE, plural } from '../lib/time';
import { options } from '../parts/controls';
import { WEEKDAYS, ZONES } from './fields';
import type { Block, Row } from './rows';

const KINDS = options({
  'recur-day-of-week': 'Certain days of the week',
  single: 'Once',
  'recur-interval': 'Every few days',
  'recur-day-of-month': 'Certain days of the month',
  cron: 'On a cron schedule',
  manual: 'Only when I turn it on',
});

/** What a kind of schedule starts with. */
function start(kind: string): Partial<Window> {
  const soon = new Date(Math.ceil(Date.now() / 3_600_000) * 3_600_000),
    at = { timeOfDay: '02:00', durationMinutes: 60 };
  switch (kind) {
    case 'single':
      return { single: { start: soon.toISOString(), end: new Date(soon.getTime() + 60 * MINUTE).toISOString() } };
    case 'cron':
      return { cron: { expression: '0 2 * * 0', durationMinutes: 60 } };
    case 'recur-interval':
      return { recurInterval: { everyDays: 7, ...at } };
    case 'recur-day-of-week':
      return { recurWeekly: { weekdays: [0], ...at } };
    case 'recur-day-of-month':
      return { recurMonthly: { daysOfMonth: [1], ...at } };
  }
  return {};
}

const repeating = (w: Window) => w.recurInterval ?? w.recurWeekly ?? w.recurMonthly;

/** One line about when it is. */
export function sayWindow(w: Window, clock: Clock, now: number): string {
  const r = repeating(w),
    lasts = (m: number) => `for ${brief(m * MINUTE)}`;
  switch (w.strategy) {
    case 'single':
      return `Once, ${clock.when(Date.parse(w.single!.start), now)} to ${clock.when(Date.parse(w.single!.end), now)}`;
    case 'cron':
      return `On the schedule ${w.cron!.expression}, ${lasts(w.cron!.durationMinutes)}`;
    case 'recur-interval':
      return `Every ${plural(w.recurInterval!.everyDays, 'day')}, ${r!.timeOfDay} ${lasts(r!.durationMinutes)}`;
    case 'recur-day-of-week':
      return `Every ${w.recurWeekly!.weekdays.map((d) => WEEKDAYS[d]!.label).join(', ')}, ${r!.timeOfDay} ${lasts(r!.durationMinutes)}`;
    case 'recur-day-of-month':
      return `Day ${w.recurMonthly!.daysOfMonth.join(', ')} of each month, ${r!.timeOfDay} ${lasts(r!.durationMinutes)}`;
  }
  return 'Only when you turn it on';
}

/** A moment as a date-and-time box wants it, in the viewer's own time. */
export const toBox = (iso?: string | null) => {
  if (!iso) return '';
  const d = new Date(iso);
  return new Date(d.getTime() - d.getTimezoneOffset() * MINUTE).toISOString().slice(0, 16);
};
/** And back again. */
export const fromBox = (v: string) => (v ? new Date(v).toISOString() : null);
const span = (minutes: number) => `${minutes}m`;
const minutes = (s: string) => Math.max(1, Math.round(Number(/^(\d+)ms$/.exec(s)?.[1] ?? 0) / MINUTE));

export function windowForm(w: Window, change: (f: (w: Window) => void) => void, s: Settings): Block[] {
  const set = (f: (w: Window) => void) =>
    change((x) => {
      f(x);
      x.updatedAt = new Date().toISOString();
    });
  const what = w.everything ? 'all' : (w.jobIDs ?? []).length || (w as { by?: string }).by === 'checks' ? 'checks' : 'hosts';
  const r = repeating(w),
    rows: Row[] = [
      { kind: 'text', label: 'Name', value: w.title, placeholder: 'For example Sunday backup', set: (v) => set((x) => (x.title = v)) },
      {
        kind: 'pick',
        label: 'Leave alone',
        value: what,
        options: options({ all: 'Everything', hosts: 'A host and all on it', checks: 'Checks I pick' }),
        set: (v) =>
          set((x) => {
            x.everything = v === 'all';
            x.dockerHostIDs = v === 'hosts' ? s.hosts.slice(0, 1).map((h) => h.id) : [];
            x.jobIDs = v === 'checks' ? (s.checks ?? []).slice(0, 1).map((c) => c.id) : [];
          }),
      },
    ];
  if (what === 'hosts')
    rows.push({
      kind: 'many',
      label: 'Which hosts',
      value: w.dockerHostIDs ?? [],
      options: s.hosts.map((h) => ({ value: h.id, label: h.name })),
      set: (v) => v.length > 0 && set((x) => (x.dockerHostIDs = v)),
    });
  if (what === 'checks')
    rows.push({
      kind: 'many',
      label: 'Which checks',
      value: w.jobIDs ?? [],
      options: (s.checks ?? []).map((c) => ({ value: c.id, label: c.name })),
      set: (v) => v.length > 0 && set((x) => (x.jobIDs = v)),
    });
  rows.push({
    kind: 'pick',
    label: 'When',
    value: w.strategy,
    options: KINDS,
    set: (v) =>
      set((x) => {
        for (const k of ['single', 'cron', 'recurInterval', 'recurWeekly', 'recurMonthly'] as const) delete x[k];
        Object.assign(x, { strategy: v, active: v !== 'manual' }, start(v));
      }),
  });
  if (w.single)
    rows.push(
      {
        kind: 'text',
        type: 'datetime-local',
        label: 'Starts',
        hint: 'In your own time',
        value: toBox(w.single.start),
        set: (v) => v && set((x) => (x.single!.start = fromBox(v)!)),
      },
      {
        kind: 'text',
        type: 'datetime-local',
        label: 'Ends',
        value: toBox(w.single.end),
        set: (v) => v && set((x) => (x.single!.end = fromBox(v)!)),
      },
    );
  if (w.recurInterval)
    rows.push({
      kind: 'count',
      label: 'Every how many days',
      min: 1,
      value: w.recurInterval.everyDays,
      set: (v) => set((x) => (x.recurInterval!.everyDays = v)),
    });
  if (w.recurWeekly)
    rows.push({
      kind: 'many',
      label: 'Days',
      value: w.recurWeekly.weekdays.map(String),
      options: [...WEEKDAYS.slice(1), WEEKDAYS[0]!],
      set: (v) => v.length && set((x) => (x.recurWeekly!.weekdays = v.map(Number).sort())),
    });
  if (w.recurMonthly)
    rows.push({
      kind: 'text',
      label: 'Days of the month',
      hint: 'Separate several with commas',
      value: w.recurMonthly.daysOfMonth.join(', '),
      set: (v) =>
        set(
          (x) =>
            (x.recurMonthly!.daysOfMonth = v
              .split(/[,\s]+/)
              .map(Number)
              .filter((n) => n >= 1 && n <= 31)),
        ),
    });
  if (w.cron)
    rows.push({
      kind: 'text',
      label: 'Cron schedule',
      hint: 'Minute, hour, day, month, weekday',
      value: w.cron.expression,
      set: (v) => set((x) => (x.cron!.expression = v)),
    });
  if (r)
    rows.push({
      kind: 'text',
      type: 'time',
      label: 'Starts at',
      value: r.timeOfDay,
      set: (v) => set((x) => (repeating(x)!.timeOfDay = v)),
    });
  const lasts = r ?? w.cron;
  if (lasts)
    rows.push({
      kind: 'length',
      label: 'Lasts',
      value: span(lasts.durationMinutes),
      set: (v) => set((x) => ((repeating(x) ?? x.cron)!.durationMinutes = minutes(v))),
    });
  rows.push(
    { kind: 'switch', label: w.strategy === 'manual' ? 'On now' : 'Turned on', value: w.active, set: (v) => set((x) => (x.active = v)) },
    { kind: 'text', label: 'Note', value: w.description ?? '', placeholder: 'Optional', set: (v) => set((x) => (x.description = v)) },
    {
      kind: 'pick',
      label: 'Fixes already running',
      hint: 'Stopping one can leave a container half restarted',
      value: w.onStart || 'allow-finish',
      options: options({ 'allow-finish': 'Let them finish', 'force-cancel': 'Stop them' }),
      set: (v) => set((x) => (x.onStart = v)),
    },
  );
  if (lasts)
    rows.push(
      { kind: 'pick', label: 'Time zone', value: w.timezone || 'UTC', options: ZONES, set: (v) => set((x) => (x.timezone = v)) },
      {
        kind: 'text',
        type: 'datetime-local',
        label: 'Not before',
        hint: 'Leave it empty for any date',
        value: toBox(w.effectiveFrom),
        set: (v) => set((x) => (x.effectiveFrom = fromBox(v))),
      },
      {
        kind: 'text',
        type: 'datetime-local',
        label: 'Not after',
        hint: 'Leave it empty for no end',
        value: toBox(w.effectiveTo),
        set: (v) => set((x) => (x.effectiveTo = fromBox(v))),
      },
    );
  return [{ rows }];
}
