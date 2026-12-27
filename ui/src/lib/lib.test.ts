import { describe, expect, it } from 'vitest';
import type { Entry } from '../api/types';
import { happenings } from './activity';
import { brief, Clock, fromSpan, readLength, sayLength } from './time';
import { lane, merge, PERIODS, percentUp, Slots, type Stretch, sayPercent, stops, strip } from './uptime';
import { shortImage } from './words';

describe('lengths of time', () => {
  it('go from Go to words and back', () => {
    expect(sayLength(fromSpan('1m0s'))).toBe('1 minute');
    expect(sayLength(fromSpan('1m30s'))).toBe('90 seconds');
    expect(sayLength(fromSpan('2160h0m0s'))).toBe('90 days');
    expect(sayLength(fromSpan('200ms'))).toBe('200 ms');
    expect(sayLength(0)).toBe('0 seconds');
  });
  it('are read the way people type them', () => {
    const cases: [string, number | null][] = [
      ['90', 90_000],
      ['60 seconds', 60_000],
      ['5 min', 300_000],
      ['1.5 hours', 5_400_000],
      ['7 days', 604_800_000],
      ['200 ms', 200],
      ['2m', 120_000],
      ['soon', null],
      ['5 parsecs', null],
    ];
    for (const [text, want] of cases) expect(readLength(text), text).toBe(want);
  });
  it('are short in lists', () => {
    expect([10, 6 * 60_000, 80 * 60_000, 120 * 60_000, 72 * 3_600_000].map(brief)).toEqual([
      '1 min',
      '6 min',
      '1 h 20 min',
      '2 h',
      '3 days',
    ]);
  });
});

describe('the clock', () => {
  it('keeps to the chosen zone', () => {
    const now = Date.UTC(2026, 11, 23, 12),
      kiwi = new Clock('Pacific/Auckland');
    expect(kiwi.when(now, now)).toBe('Today 01:00');
    expect(kiwi.when(now - 3 * 86_400_000, now)).toBe('Mon 21 Dec, 01:00');
  });
});

const H = 3_600_000,
  now = 100 * 24 * H,
  day = PERIODS[0]!;
const down = (from: number, to: number): Stretch[] => [
  { since: now - 30 * H, until: now - from * H, mood: 1 },
  { since: now - from * H, until: now - to * H, mood: 2 },
  { since: now - to * H, until: now, mood: 1 },
];

describe('uptime', () => {
  it('counts only the time that was measured', () => {
    expect(percentUp(down(12, 6), now - 24 * H, now)).toBe(75);
    expect(percentUp([{ since: now - H, until: now, mood: 0 }], now - 24 * H, now)).toBeNull();
    expect(sayPercent(99.96)).toBe('99.96%');
    expect(sayPercent(99.2)).toBe('99.2%');
  });
  it('lets a stretch that grew replace itself', () => {
    const a = merge(new Map(), [['h', 'a', 1, 5, 1]]),
      b = merge(a, [
        ['h', 'a', 1, 9, 1],
        ['h', 'a', 9, 10, 2],
      ]);
    expect(b.get('h/a')).toEqual([
      { since: 1, until: 9, mood: 1 },
      { since: 9, until: 10, mood: 2 },
    ]);
  });
  it('draws even a short outage tall enough to see', () => {
    const bars = strip(down(5.1, 5.05), new Slots(day, now));
    expect(bars.down).toContain('v52.0');
    expect(bars.none).toBe('');
  });
  it('makes one stop of a long problem', () => {
    const { trouble } = lane([down(20, 18), down(5, 4)], new Slots(day, now));
    expect(stops(trouble)).toHaveLength(2);
  });
});

describe('activity', () => {
  let id = 0;
  const e = (kind: string, minute: number, more: Partial<Entry> = {}): Entry => ({
    id: ++id,
    at: new Date(minute * 60_000).toISOString(),
    host: 'local',
    app: 'sonarr',
    said: '',
    check: '',
    kind,
    action: '',
    try: 0,
    why: '',
    ...more,
  });
  const between = (from: number, to: number) => new Clock('UTC').between(from, to);
  const say = (list: Entry[]) => happenings(list, between).map((h) => `${h.title} | ${h.text}${h.end === null ? ' …' : ''}`);
  it('tells a problem as one thing', () => {
    const list = [
      e('failing', 0, { why: 'unhealthy' }),
      e('fix', 1, { action: 'restart', try: 1 }),
      e('waiting', 2, { try: 1 }),
      e('fix', 5, { action: 'restart', try: 2 }),
    ];
    expect(say(list)).toEqual(['Health check failing | Restarting, attempt 2 …']);
    expect(say([...list, e('recovered', 12)])).toEqual(['Health check failing | Restarted twice, recovered, after 12 min']);
    expect(say([...list, e('gave-up', 12, { why: '3 tries didn’t help' })])).toEqual([
      'Health check failing | Action required: 3 tries didn’t help …',
    ]);
  });
  it('keeps what every try of a script printed with its problem', () => {
    const list = [
      e('failing', 0),
      e('fix', 1, { action: 'script', try: 1 }),
      e('waiting', 2, { said: 'one' }),
      e('fix', 5, { action: 'script', try: 2 }),
      e('waiting', 6, { said: 'two' }),
      e('recovered', 9),
    ];
    expect(happenings(list, between).map((h) => h.said)).toEqual(['one\n\ntwo']);
  });
  it('doesn’t say started when the start failed', () => {
    expect(
      say([
        e('fix', 0, { action: 'start', why: 'asked for by ashish' }),
        e('waiting', 1, { why: 'the action failed: port is already allocated', check: 'c1' }),
      ]),
    ).toEqual(['Start failed, requested by ashish | Port is already allocated …']);
  });
  it('ends with the action when no check follows the app', () => {
    const alone = [
      e('fix', 0, { action: 'restart', why: 'asked for by ashish', check: '' }),
      e('waiting', 1, { why: 'the action finished', check: '' }),
    ];
    expect(say(alone)).toEqual(['Restarted by ashish | Completed']);
  });
  it('makes one line of a pause, and doesn’t say stopped again after it', () => {
    const first = e('stopped', 1),
      nightly = [0, 1440, 2880].flatMap((m) => [
        e('paused', m + 420, { why: 'maintenance: Daily Backup' }),
        e('resumed', m + 510),
        e('stopped', m + 511),
      ]);
    expect(say([first, ...nightly.slice(0, 6)])).toEqual([
      'Paused for Daily Backup | From 07:00 to 08:30, monitoring resumed',
      'Paused for Daily Backup | From 07:00 to 08:30, monitoring resumed',
      'Stopped | ',
    ]);
    expect(say([e('paused', 0, { why: 'paused with Media' }), e('resumed', 1500)])).toEqual([
      'Paused with Media | From Thu 1 Jan, 00:00 to Fri 2, 01:00, monitoring resumed',
    ]);
  });
  it('shows how each thing went', () => {
    const looks = (list: Entry[]) => happenings(list, between).map((h) => (h.bad ? `${h.look}!` : h.look));
    const broken = [e('failing', 0), e('fix', 1, { action: 'restart', try: 1 })];
    expect(looks(broken)).toEqual(['failing!']);
    expect(looks([...broken, e('recovered', 3)])).toEqual(['recovered']);
    expect(looks([e('fix', 5, { action: 'start', why: 'asked for by a' }), e('waiting', 6, { why: 'the action failed: no' })])).toEqual([
      'failed!',
    ]);
    expect(looks([e('went-back', 7), e('updated', 8, { why: 'a:1 to a:2' })])).toEqual(['updated', 'undone']);
  });
  it('names the version that was undone', () => {
    expect(say([e('went-back', 1, { why: 'host:5000/a/plex:1.42: unhealthy' })])).toEqual(['Update to 1.42 rolled back | Unhealthy']);
  });
  it('names who asked, and keeps updates apart', () => {
    expect(
      say([
        e('fix', 0, { action: 'restart', why: 'asked for by ashish' }),
        e('recovered', 1),
        e('updated', 3, { why: 'ghcr.io/a/web:1.0 to ghcr.io/a/web:1.1' }),
      ]),
    ).toEqual(['Updated from 1.0 to 1.1 | Health checks passed', 'Restarted by ashish | Healthy again']);
  });
});

it('shortens image names', () => {
  expect(['nginx', 'ghcr.io/a/b:1.2', 'host:5000/a', 'a:1@sha256:abc'].map(shortImage)).toEqual(['nginx', '1.2', 'a', '1']);
});
