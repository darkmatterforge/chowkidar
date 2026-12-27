// The settings pages that are a form of their own, as rows.

import type { JSX } from 'preact';
import { api } from '../api/client';
import type { Look, Settings } from '../api/types';
import { apps, canChange, entries, forget, hello, looked, lookSoon, now, uptime } from '../lib/live';
import { go } from '../lib/router';
import { change, edit, saved } from '../lib/settings';
import { ago, fromSpan, sayLength } from '../lib/time';
import { PERIODS } from '../lib/uptime';
import { attempt, confirm, copy, options } from '../parts/controls';
import { agentOptions, LEVELS, savedSettings, WEEKDAYS, ZONES, zoneRow } from './fields';
import { Keys } from './keys';
import { openPassword } from './password';
import { signOnBlocks } from './people';
import { type Block, Cards, type Row } from './rows';

export interface Page {
  slug: string;
  title: string;
  intro: string;
  blocks?: (s: Settings) => Block[];
  parent?: string; // reached from another page, not from the list at the side
}

/** Rows for one part of the settings, without saying which part each time. */
const at =
  <K extends keyof Settings>(part: K) =>
  (f: (x: Settings[K]) => void) =>
    edit((s) => f(s[part]));

const LOOK_EVERY = options({
  '4h0m0s': 'Every 4 hours',
  '8h0m0s': 'Every 8 hours',
  '24h0m0s': 'Daily',
  '168h0m0s': 'Weekly',
  '0s': 'Manually',
});

function updates(s: Settings): Block[] {
  const u = s.updates,
    set = at('updates'),
    known = LOOK_EVERY.some((o) => o.value === u.lookEvery);
  const lookNow = () => attempt(api.look, 'Checking for updates.').then(lookSoon);
  const day: Row[] =
    u.install === 'week'
      ? [{ kind: 'pick', label: 'Day', value: String(u.day % 7), options: WEEKDAYS, set: (v) => set((x) => (x.day = Number(v))) }]
      : u.install === 'month'
        ? [
            {
              kind: 'pick',
              label: 'Day of the month',
              value: String(Math.min(Math.max(u.day, 1), 28)),
              options: Array.from({ length: 28 }, (_, i) => ({ value: String(i + 1), label: String(i + 1) })),
              set: (v) => set((x) => (x.day = Number(v))),
            },
          ]
        : [];
  return [
    {
      title: 'Update checks',
      rows: [
        {
          kind: 'pick',
          label: 'Check interval',
          hint: 'Docker Hub applies rate limits',
          value: u.lookEvery,
          options: known ? LOOK_EVERY : [...LOOK_EVERY, { value: u.lookEvery, label: `Every ${sayLength(fromSpan(u.lookEvery))}` }],
          set: (v) => set((x) => (x.lookEvery = v)),
        },
        {
          kind: 'button',
          label: 'Manual check',
          hint: looked.value ? `Last checked ${ago(now.value - Date.parse(looked.value))}` : 'Not checked yet',
          button: 'Check for updates',
          press: lookNow,
        },
        {
          kind: 'pick',
          label: 'Versions to consider',
          value: u.sameTag ? 'same' : 'newer',
          options: options({ newer: 'Newer versions and rebuilt images', same: 'Rebuilt images of the same tag only' }),
          set: (v) => set((x) => (x.sameTag = v === 'same')),
        },
        {
          kind: 'length',
          label: 'Minimum release age',
          hint: 'Avoids installing faulty releases on the first day',
          value: u.minAge,
          none: 'No delay',
          set: (v) => set((x) => (x.minAge = v)),
        },
      ],
    },
    {
      title: 'Installation',
      rows: [
        {
          kind: 'pick',
          label: 'When an update is available',
          value: u.do,
          options: options({ install: 'Install automatically', ask: 'Ask for approval', tell: 'Notify only' }),
          set: (v) => set((x) => (x.do = v)),
        },
        {
          kind: 'pick',
          label: 'Installation schedule',
          value: u.install,
          options: options({ day: 'Daily', week: 'Weekly', month: 'Monthly', cron: 'Cron schedule' }),
          set: (v) =>
            set((x) => {
              x.install = v;
              if (v === 'cron' && !x.cron) x.cron = '0 3 * * *';
            }),
        },
        ...day,
        u.install === 'cron'
          ? {
              kind: 'text',
              label: 'Cron schedule',
              hint: 'Minute, hour, day, month, weekday',
              value: u.cron,
              set: (v) => set((x) => (x.cron = v)),
            }
          : { kind: 'text', type: 'time', label: 'Time', value: u.at, set: (v) => set((x) => (x.at = v)) },
        zoneRow(s),
        {
          kind: 'switch',
          label: 'Update databases automatically',
          hint: 'Rolling back a database isn’t always possible. Its data is backed up before the update',
          value: u.databases,
          set: (v) => set((x) => (x.databases = v)),
        },
        {
          kind: 'pick',
          label: 'Major version updates, such as 4 to 5',
          value: u.major ? 'too' : 'wait',
          options: options({ wait: 'Require approval', too: 'Install automatically' }),
          set: (v) => set((x) => (x.major = v === 'too')),
        },
        {
          kind: 'switch',
          label: 'Roll back unhealthy updates',
          hint: 'The previous version is kept until the new one is healthy',
          value: !u.keepBroken,
          set: (v) => set((x) => (x.keepBroken = !v)),
        },
        { kind: 'length', label: 'Keep previous images for', value: u.keepOld, set: (v) => set((x) => (x.keepOld = v)) },
      ],
    },
  ];
}

export function messages(s: Settings): Block[] {
  const m = s.messages,
    set = at('messages');
  return [
    {
      rows: [
        {
          kind: 'wide',
          label: 'Notification level',
          body: () => <Cards label="Notification level" value={m.level} options={LEVELS} pick={(v) => set((x) => (x.level = v))} />,
        },
        {
          kind: 'switch',
          label: 'Quiet hours',
          hint: 'Only messages that require action are sent',
          value: m.quiet,
          set: (v) => set((x) => (x.quiet = v)),
        },
        ...(m.quiet
          ? ([
              { kind: 'text', type: 'time', label: 'Quiet hours start', value: m.quietFrom, set: (v) => set((x) => (x.quietFrom = v)) },
              { kind: 'text', type: 'time', label: 'Quiet hours end', value: m.quietTo, set: (v) => set((x) => (x.quietTo = v)) },
            ] as Row[])
          : []),
        {
          kind: 'switch',
          label: 'Daily summary',
          hint: 'Uptime, problems and available updates',
          value: m.summary,
          set: (v) => set((x) => (x.summary = v)),
        },
        ...(m.summary
          ? [{ kind: 'text', type: 'time', label: 'Summary time', value: m.summaryAt, set: (v) => set((x) => (x.summaryAt = v)) } as Row]
          : []),
        ...(m.quiet || m.summary ? [zoneRow(s)] : []),
        {
          kind: 'pick',
          label: 'Simultaneous problems',
          value: m.separate ? 'each' : 'one',
          options: options({ one: 'Combine into one message', each: 'Send separate messages' }),
          set: (v) => set((x) => (x.separate = v === 'each')),
        },
        {
          kind: 'length',
          label: 'Notification delay',
          hint: 'Prevents messages for problems that resolve quickly',
          value: m.waitFirst,
          none: 'No delay',
          set: (v) => set((x) => (x.waitFirst = v)),
        },
        {
          kind: 'length',
          label: 'Reminder interval for open problems',
          value: m.remindEvery,
          none: 'Never',
          set: (v) => set((x) => (x.remindEvery = v)),
        },
        { kind: 'switch', label: 'Notify when Chowkidar starts', value: m.sayStart, set: (v) => set((x) => (x.sayStart = v)) },
        ...(m.sayStart
          ? [
              {
                kind: 'many',
                label: 'Startup notification agents',
                none: 'All agents',
                value: m.startTell ?? [],
                options: agentOptions(s),
                set: (v) => set((x) => (x.startTell = v)),
              } as Row,
            ]
          : []),
      ],
    },
  ];
}

/** Small pictures of the three ways to draw the apps. */
const PICTURES: Record<Look['graph'], JSX.Element> = (() => {
  const box = (x: number, y: number, w: number, h: number) => `M${x} ${y}h${w}v${h}h-${w}z`;
  const bars = (x: number, y: number, w: number, h: number, n: number, red: number[]) =>
    Array.from({ length: n }, (_, i) => [box(+(x + (i * w) / n).toFixed(1), y, +((w / n) * 0.7).toFixed(1), h), red.includes(i)] as const);
  const draw = (text: string, back: string, list: (readonly [string, boolean])[]) => (
    <svg viewBox="0 0 160 90" aria-hidden="true">
      <path d={back} fill="var(--panel-2)" />
      <path d={text} fill="var(--line-2)" />
      <path
        d={list
          .filter(([, r]) => !r)
          .map(([d]) => d)
          .join('')}
        fill="var(--ok)"
      />
      <path
        d={list
          .filter(([, r]) => r)
          .map(([d]) => d)
          .join('')}
        fill="var(--down)"
      />
    </svg>
  );
  const six = [0, 1, 2, 3, 4, 5],
    x = (i: number) => (i % 3) * 49,
    y = (i: number) => (i > 2 ? 40 : 0);
  return {
    cards: draw(
      [0, 1, 2].map((i) => box(8, 8 + i * 26, 34, 4) + box(136, 8 + i * 26, 16, 4)).join(''),
      '',
      [[20], [21, 22], []].flatMap((r, i) => bars(8, 15 + i * 26, 144, 11, 24, r)),
    ),
    table: draw(
      six.map((i) => box(8, 10 + i * 13, 30, 4) + box(46, 10 + i * 13, 22, 4) + box(140, 10 + i * 13, 12, 4)).join(''),
      '',
      [[15], [], [8, 9], [], [], [3]].flatMap((r, i) => bars(76, 8 + i * 13, 56, 8, 16, r)),
    ),
    grid: draw(
      six.map((i) => box(14 + x(i), 14 + y(i), 20, 4) + box(14 + x(i), 21 + y(i), 13, 7)).join(''),
      six.map((i) => box(8 + x(i), 8 + y(i), 45, 35)).join(''),
      [[7], [], [], [], [2, 3], []].flatMap((r, i) => bars(14 + x(i), 33 + y(i), 33, 5, 9, r)),
    ),
  };
})();

function appearance(s: Settings): Block[] {
  const l = s.look,
    set = at('look');
  return [
    {
      rows: [
        {
          kind: 'wide',
          label: 'Graph type',
          hint: 'Display of app health on the dashboard',
          body: () => (
            <Cards
              label="Graph type"
              value={l.graph}
              options={[
                { value: 'cards', title: 'Cards', text: 'Full history bar for each app', picture: PICTURES.cards },
                { value: 'table', title: 'Table', text: 'Compact rows for many apps', picture: PICTURES.table },
                { value: 'grid', title: 'Grid', text: 'Tiles, suited to wall displays', picture: PICTURES.grid },
              ]}
              pick={(v) => set((x) => (x.graph = v as Look['graph']))}
            />
          ),
        },
        {
          kind: 'pick',
          label: 'Theme',
          value: l.theme,
          options: options({ auto: 'System default', light: 'Light', dark: 'Dark' }),
          set: (v) => set((x) => (x.theme = v as Look['theme'])),
        },
        {
          kind: 'switch',
          label: 'Animated background',
          hint: 'A container port with a moving light',
          value: !l.plain,
          set: (v) => set((x) => (x.plain = !v)),
        },
        {
          kind: 'pick',
          label: 'Default period',
          value: l.period,
          options: PERIODS.map((p) => ({ value: p.key, label: p.label })),
          set: (v) => set((x) => (x.period = v)),
        },
        {
          kind: 'pick',
          label: 'Default grouping',
          value: l.groupBy,
          options: options({ app: 'Group', host: 'Host', type: 'Type' }),
          set: (v) => set((x) => (x.groupBy = v as Look['groupBy'])),
        },
        { kind: 'switch', label: 'Expand healthy groups', value: l.openHealthy, set: (v) => set((x) => (x.openHealthy = v)) },
        { kind: 'length', label: 'Refresh interval', value: l.refreshEvery, set: (v) => set((x) => (x.refreshEvery = v)) },
        {
          kind: 'pick',
          label: 'Time zone',
          value: l.zone,
          options: [{ value: '', label: 'System default' }, ...ZONES],
          set: (v) => set((x) => (x.zone = v)),
        },
      ],
    },
  ];
}

/** What everyone finds here: who they are, their password, and the way out. */
function mine(): Row[] {
  const me = hello.value?.me,
    out = () =>
      attempt(async () => {
        await api.signOut();
        forget();
        hello.value = await api.hello();
        go('/');
      });
  return [
    { kind: 'button', label: `Signed in as ${me?.name ?? ''}`, button: 'Sign out', press: out },
    ...(me?.password
      ? [
          {
            kind: 'button',
            label: 'Password',
            hint: 'Changing it signs you out on all other devices',
            button: 'Change',
            press: openPassword,
          } as Row,
        ]
      : []),
  ];
}

function account(s: Settings): Block[] {
  if (!canChange.value) return [{ rows: mine() }];
  if (s.signIn.off)
    return [
      {
        rows: [
          {
            kind: 'button',
            label: 'Authentication is disabled',
            hint: 'Anyone with access to this address can control your containers',
            button: 'Enable',
            press: () =>
              attempt(async () => {
                await change((x) => (x.signIn.off = false));
                location.reload();
              }),
          },
        ],
      },
    ];
  const off = async () => {
    if (
      await confirm({
        title: 'Disable authentication?',
        text: 'Anyone with access to this address will be able to control your containers. Only continue if a reverse proxy handles authentication.',
        yes: 'Disable',
      })
    )
      await attempt(async () => {
        await change((x) => (x.signIn.off = true));
        hello.value = await api.hello();
      }, 'Authentication disabled.');
  };
  return [
    {
      tab: 'Sign-in',
      rows: [
        ...mine(),
        {
          kind: 'button',
          label: 'Disable authentication',
          hint: 'Only recommended behind a reverse proxy that handles authentication',
          button: 'Disable',
          red: true,
          press: off,
        },
      ],
    },
    {
      tab: 'API keys',
      rows: [
        {
          kind: 'wide',
          label: 'API keys',
          hint: 'Sent as “Authorization: Bearer …”. API keys can’t read or change settings',
          body: () => <Keys keys={s.signIn.keys ?? []} />,
        },
      ],
    },
  ];
}

const users = (s: Settings): Block[] => signOnBlocks(s, at('signIn'), saved.value?.ssoBack ?? '', () => copy(saved.value?.ssoBack ?? ''));

function advanced(s: Settings): Block[] {
  const v = s.server,
    set = at('server'),
    n = s.newChecks,
    fresh = at('newChecks'),
    d = s.data,
    data = at('data');
  const clear = async () => {
    if (
      await confirm({
        title: 'Delete all history?',
        text: 'Uptime, problems and activity are permanently deleted. This can’t be undone.',
        yes: 'Delete',
        type: 'history',
      })
    )
      await attempt(async () => {
        await api.clearHistory();
        entries.value = [];
        uptime.value = new Map();
        lookSoon();
      }, 'History deleted.');
  };
  return [
    {
      tab: 'General',
      rows: [
        {
          kind: 'text',
          type: 'url',
          label: 'Web address',
          hint: 'Used for links in notifications',
          value: v.webAddress,
          placeholder: 'https://chowkidar.example.com',
          set: (x) => set((y) => (y.webAddress = x.trim())),
        },
        {
          kind: 'button',
          label: 'Current address',
          hint: location.origin,
          button: 'Use',
          disabled: v.webAddress === location.origin,
          press: () => set((y) => (y.webAddress = location.origin)),
        },
        { kind: 'text', label: 'Name in notifications', value: v.name, placeholder: 'Server 1', set: (x) => set((y) => (y.name = x)) },
        zoneRow(s),
        { kind: 'length', label: 'HTTP request timeout', value: v.webTimeout, set: (x) => set((y) => (y.webTimeout = x)) },
        { kind: 'count', label: 'Idle connections', value: v.idleConns, min: 1, set: (x) => set((y) => (y.idleConns = x)) },
        { kind: 'count', label: 'Idle connections per host', value: v.idlePerHost, min: 1, set: (x) => set((y) => (y.idlePerHost = x)) },
        { kind: 'length', label: 'Idle connection timeout', value: v.idleFor, set: (x) => set((y) => (y.idleFor = x)) },
      ],
    },
    {
      tab: 'Check defaults',
      title: 'Default values for new checks',
      rows: [
        { kind: 'length', label: 'Check interval', value: n.every, set: (x) => fresh((y) => (y.every = x)) },
        {
          kind: 'count',
          label: 'Failure threshold',
          hint: 'Failed checks in a row before an app counts as failing',
          value: n.badChecks,
          min: 1,
          set: (x) => fresh((y) => (y.badChecks = x)),
        },
        {
          kind: 'count',
          label: 'Recovery threshold',
          hint: 'Successful checks in a row before an app counts as healthy',
          value: n.goodChecks,
          min: 1,
          set: (x) => fresh((y) => (y.goodChecks = x)),
        },
        {
          kind: 'count',
          label: 'Maximum attempts',
          value: n.maxTries,
          none: 'Never',
          set: (x) => fresh((y) => (y.maxTries = x)),
        },
        {
          kind: 'length',
          label: 'Reset attempts after',
          hint: 'Time an app must stay healthy before attempts are counted from zero',
          value: n.forgetAfter,
          set: (x) => fresh((y) => (y.forgetAfter = x)),
        },
        { kind: 'length', label: 'Delay between attempts', value: n.wait, set: (x) => fresh((y) => (y.wait = x)) },
        { kind: 'length', label: 'Action timeout', value: n.timeout, set: (x) => fresh((y) => (y.timeout = x)) },
      ],
    },
    {
      tab: 'General',
      title: 'Recovery actions',
      rows: [
        { kind: 'count', label: 'Concurrent actions', value: v.sideBySide, min: 1, set: (x) => set((y) => (y.sideBySide = x)) },
        {
          kind: 'length',
          label: 'Startup delay',
          hint: 'Allows apps to start before monitoring begins',
          value: v.startDelay,
          none: 'No delay',
          set: (x) => set((y) => (y.startDelay = x)),
        },
      ],
    },
    {
      tab: 'Credentials and scripts',
      title: 'Shared by checks',
      rows: [
        {
          kind: 'button',
          label: 'Credentials',
          hint: 'For databases and websites. Stored encrypted',
          button: `Manage (${s.logins?.length ?? 0})`,
          press: () => go('/settings/logins'),
        },
        {
          kind: 'button',
          label: 'Scripts',
          hint: 'Script files for checks and recovery actions',
          button: `Manage (${s.scripts?.length ?? 0})`,
          press: () => go('/settings/scripts'),
        },
      ],
    },
    {
      tab: 'Data and logs',
      rows: [
        { kind: 'length', label: 'History retention', value: d.keepHistory, set: (x) => data((y) => (y.keepHistory = x)) },
        {
          kind: 'button',
          label: 'Backup',
          hint: 'Settings and history in one file. Store the secret key with it, as it is required to restore passwords',
          button: 'Download',
          press: () => location.assign('/api/backup'),
        },
        {
          kind: 'pick',
          label: 'Log level',
          value: d.logLevel,
          options: options({ info: 'Info', debug: 'Debug', warn: 'Warnings', error: 'Errors' }),
          set: (x) => data((y) => (y.logLevel = x)),
        },
        { kind: 'switch', label: 'Write logs to files', value: d.logToFile, set: (x) => data((y) => (y.logToFile = x)) },
        { kind: 'length', label: 'Log retention', value: d.keepLogs, none: 'No limit', set: (x) => data((y) => (y.keepLogs = x)) },
        {
          kind: 'button',
          label: 'Delete history',
          hint: 'Permanently deletes uptime, problems and activity',
          button: 'Delete',
          red: true,
          press: clear,
        },
      ],
    },
  ];
}

const PAGES: Page[] = [
  { slug: 'checks', title: 'Checks', intro: 'What is monitored, and how failures are handled.' },
  { slug: 'groups', title: 'Groups', intro: 'Organize apps on the dashboard. Assignments here override labels.' },
  { slug: 'hosts', title: 'Hosts', intro: 'Docker hosts and Kubernetes clusters to monitor.' },
  {
    slug: 'notifications',
    title: 'Notifications',
    intro: 'Each problem is sent as a single message that is updated as its status changes.',
    blocks: messages,
  },
  { slug: 'image-updates', title: 'Image updates', intro: 'How new app versions are found and installed.', blocks: updates },
  { slug: 'registries', title: 'Registries', intro: 'Credentials for private image registries. Public registries need no configuration.' },
  { slug: 'maintenance', title: 'Maintenance', intro: 'Scheduled periods when monitoring and recovery actions are paused.' },
  { slug: 'appearance', title: 'Appearance', intro: 'Default display options for the dashboard.', blocks: appearance },
  { slug: 'people', title: 'Users', intro: 'Who can sign in, and what they can do.', blocks: users },
  { slug: 'access', title: 'User groups', intro: 'What the users in each group can do.', parent: 'people' },
  { slug: 'account', title: 'Account', intro: 'Your sign-in settings and API keys.', blocks: account },
  { slug: 'advanced', title: 'Advanced', intro: 'System settings. The defaults suit most installations.', blocks: advanced },
  {
    slug: 'logins',
    title: 'Credentials',
    intro: 'Used by database and website checks. Stored encrypted.',
    parent: 'advanced',
  },
  { slug: 'scripts', title: 'Scripts', intro: 'Script files available to checks and recovery actions.', parent: 'advanced' },
];

/** The pages for whoever is here: all of them, or only their own account. */
export const pages = (): Page[] =>
  canChange.value ? PAGES : PAGES.filter((p) => p.slug === 'account').map((p) => ({ ...p, title: 'Your account', intro: '' }));

/** The number beside a page's name. */
export function countOf(slug: string): number | undefined {
  const s = saved.value && savedSettings();
  if (!s) return undefined;
  return {
    checks: s.checks?.length ?? 0,
    groups: new Set(apps.value.map((a) => a.group).filter(Boolean)).size,
    hosts: s.hosts.length,
    notifications: s.agents?.length ?? 0,
    registries: s.registries?.length ?? 0,
    maintenance: s.windows?.length ?? 0,
    people: s.signIn.people?.length ?? 0,
  }[slug];
}
