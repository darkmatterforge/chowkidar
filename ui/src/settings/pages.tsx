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
import { agentOptions, LEVELS, PLACE_SECRET, savedSettings, WEEKDAYS, ZONES, zoneRow } from './fields';
import { Keys } from './keys';
import { openPassword } from './password';
import { newcomerRow } from './people';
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
  '24h0m0s': 'Once a day',
  '168h0m0s': 'Once a week',
  '0s': 'Only when I ask',
});

function updates(s: Settings): Block[] {
  const u = s.updates,
    set = at('updates'),
    known = LOOK_EVERY.some((o) => o.value === u.lookEvery);
  const lookNow = () => attempt(api.look, 'Looking for new versions.').then(lookSoon);
  const day: Row[] =
    u.install === 'week'
      ? [{ kind: 'pick', label: 'On', value: String(u.day % 7), options: WEEKDAYS, set: (v) => set((x) => (x.day = Number(v))) }]
      : u.install === 'month'
        ? [
            {
              kind: 'pick',
              label: 'On day',
              value: String(Math.min(Math.max(u.day, 1), 28)),
              options: Array.from({ length: 28 }, (_, i) => ({ value: String(i + 1), label: String(i + 1) })),
              set: (v) => set((x) => (x.day = Number(v))),
            },
          ]
        : [];
  return [
    {
      title: 'Finding them',
      rows: [
        {
          kind: 'pick',
          label: 'Look for new versions',
          hint: 'Docker Hub limits how often anyone may ask',
          value: u.lookEvery,
          options: known ? LOOK_EVERY : [...LOOK_EVERY, { value: u.lookEvery, label: `Every ${sayLength(fromSpan(u.lookEvery))}` }],
          set: (v) => set((x) => (x.lookEvery = v)),
        },
        {
          kind: 'button',
          label: 'Look now',
          hint: looked.value ? `Last looked ${ago(now.value - Date.parse(looked.value))}` : 'It hasn’t looked yet',
          button: 'Look now',
          press: lookNow,
        },
        {
          kind: 'pick',
          label: 'Which versions count',
          value: u.sameTag ? 'same' : 'newer',
          options: options({ newer: 'Newer version numbers too', same: 'Same tag, newer image' }),
          set: (v) => set((x) => (x.sameTag = v === 'same')),
        },
        {
          kind: 'length',
          label: 'Wait until a version is at least',
          hint: 'Lets others find the bad ones first',
          value: u.minAge,
          none: 'No wait',
          set: (v) => set((x) => (x.minAge = v)),
        },
      ],
    },
    {
      title: 'Installing them',
      rows: [
        {
          kind: 'pick',
          label: 'When there’s a new version',
          value: u.do,
          options: options({ install: 'Install it by itself', ask: 'Ask me first', tell: 'Only tell me' }),
          set: (v) => set((x) => (x.do = v)),
        },
        {
          kind: 'pick',
          label: 'Install',
          value: u.install,
          options: options({ day: 'Every day', week: 'Every week', month: 'Every month', cron: 'On a cron schedule' }),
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
          : { kind: 'text', type: 'time', label: 'At', value: u.at, set: (v) => set((x) => (x.at = v)) },
        zoneRow(s),
        {
          kind: 'switch',
          label: 'Update databases too',
          hint: 'Off unless you turn it on. Going back isn’t always safe, so a copy of the data is taken first',
          value: u.databases,
          set: (v) => set((x) => (x.databases = v)),
        },
        {
          kind: 'pick',
          label: 'Big version jumps, like 4 to 5',
          value: u.major ? 'too' : 'wait',
          options: options({ wait: 'Wait for my OK', too: 'Install them too' }),
          set: (v) => set((x) => (x.major = v === 'too')),
        },
        {
          kind: 'switch',
          label: 'Go back if the new one isn’t healthy',
          hint: 'The old one is kept until the new one is healthy',
          value: !u.keepBroken,
          set: (v) => set((x) => (x.keepBroken = !v)),
        },
        { kind: 'length', label: 'Keep old images for', value: u.keepOld, set: (v) => set((x) => (x.keepOld = v)) },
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
          label: 'When should it message you?',
          body: () => (
            <Cards label="When should it message you?" value={m.level} options={LEVELS} pick={(v) => set((x) => (x.level = v))} />
          ),
        },
        {
          kind: 'switch',
          label: 'Quiet at night',
          hint: 'Then only when you’re needed',
          value: m.quiet,
          set: (v) => set((x) => (x.quiet = v)),
        },
        ...(m.quiet
          ? ([
              { kind: 'text', type: 'time', label: 'Quiet from', value: m.quietFrom, set: (v) => set((x) => (x.quietFrom = v)) },
              { kind: 'text', type: 'time', label: 'Until', value: m.quietTo, set: (v) => set((x) => (x.quietTo = v)) },
            ] as Row[])
          : []),
        {
          kind: 'switch',
          label: 'Daily summary',
          hint: 'Uptime, problems and image updates',
          value: m.summary,
          set: (v) => set((x) => (x.summary = v)),
        },
        ...(m.summary
          ? [{ kind: 'text', type: 'time', label: 'Summary at', value: m.summaryAt, set: (v) => set((x) => (x.summaryAt = v)) } as Row]
          : []),
        ...(m.quiet || m.summary ? [zoneRow(s)] : []),
        {
          kind: 'pick',
          label: 'If several things fail together',
          value: m.separate ? 'each' : 'one',
          options: options({ one: 'Send one message for all of them', each: 'Send one for each' }),
          set: (v) => set((x) => (x.separate = v === 'each')),
        },
        {
          kind: 'length',
          label: 'Wait before the first message',
          hint: 'A blip that fixes itself stays quiet',
          value: m.waitFirst,
          none: 'No wait',
          set: (v) => set((x) => (x.waitFirst = v)),
        },
        {
          kind: 'length',
          label: 'Remind me while it’s still broken, every',
          value: m.remindEvery,
          none: 'Never',
          set: (v) => set((x) => (x.remindEvery = v)),
        },
        { kind: 'switch', label: 'Say when Chowkidar starts', value: m.sayStart, set: (v) => set((x) => (x.sayStart = v)) },
        ...(m.sayStart
          ? [
              {
                kind: 'many',
                label: 'Who hears that',
                none: 'Every agent',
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
          hint: 'How each app’s health is drawn on the dashboard',
          body: () => (
            <Cards
              label="Graph type"
              value={l.graph}
              options={[
                { value: 'cards', title: 'Cards', text: 'A full bar for every app', picture: PICTURES.cards },
                { value: 'table', title: 'Table', text: 'One line each, fits the most apps', picture: PICTURES.table },
                { value: 'grid', title: 'Grid', text: 'Tiles, good on a wall screen', picture: PICTURES.grid },
              ]}
              pick={(v) => set((x) => (x.graph = v as Look['graph']))}
            />
          ),
        },
        {
          kind: 'pick',
          label: 'Theme',
          value: l.theme,
          options: options({ auto: 'Match my device', light: 'Light', dark: 'Dark' }),
          set: (v) => set((x) => (x.theme = v as Look['theme'])),
        },
        {
          kind: 'switch',
          label: 'Moving background',
          hint: 'A container port with your apps on it, and a torch that looks along them',
          value: !l.plain,
          set: (v) => set((x) => (x.plain = !v)),
        },
        {
          kind: 'pick',
          label: 'Period',
          value: l.period,
          options: PERIODS.map((p) => ({ value: p.key, label: p.label })),
          set: (v) => set((x) => (x.period = v)),
        },
        {
          kind: 'pick',
          label: 'Group by',
          value: l.groupBy,
          options: options({ app: 'Group', host: 'Host', type: 'Type' }),
          set: (v) => set((x) => (x.groupBy = v as Look['groupBy'])),
        },
        { kind: 'switch', label: 'Open healthy groups too', value: l.openHealthy, set: (v) => set((x) => (x.openHealthy = v)) },
        { kind: 'length', label: 'Refresh every', value: l.refreshEvery, set: (v) => set((x) => (x.refreshEvery = v)) },
        {
          kind: 'pick',
          label: 'Time zone',
          value: l.zone,
          options: [{ value: '', label: 'My device’s own' }, ...ZONES],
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
            hint: 'Changing it signs you out everywhere else',
            button: 'Change it',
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
            label: 'The sign-in is off',
            hint: 'Anyone who can reach this page can control your containers',
            button: 'Turn it on',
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
        title: 'Turn the sign-in off?',
        text: 'Anyone who can reach this page could then control your containers. Only do this when something in front of Chowkidar asks for a sign-in.',
        yes: 'Turn it off',
      })
    )
      await attempt(async () => {
        await change((x) => (x.signIn.off = true));
        hello.value = await api.hello();
      }, 'The sign-in is off.');
  };
  return [
    {
      tab: 'Sign-in',
      rows: [
        ...mine(),
        {
          kind: 'button',
          label: 'Turn the sign-in off',
          hint: 'Anyone who can reach this page could then control your containers',
          button: 'Turn off',
          red: true,
          press: off,
        },
      ],
    },
    { tab: 'Single sign-on', rows: signOn(s) },
    {
      tab: 'Keys',
      rows: [
        {
          kind: 'wide',
          label: 'Keys for scripts and other apps',
          hint: 'Send one along as “Authorization: Bearer …”. No key can read or change the settings',
          body: () => <Keys keys={s.signIn.keys ?? []} />,
        },
      ],
    },
  ];
}

/** Any OpenID Connect server: where it is, and how it says who is in which group. */
function signOn(s: Settings): Row[] {
  const o = s.signIn.sso,
    set = at('signIn');
  return [
    {
      kind: 'switch',
      label: 'Use my own sign-in server',
      hint: 'Such as authentik, Keycloak or Authelia, over OpenID Connect. Passwords keep working too',
      value: o.on,
      set: (v) => set((x) => (x.sso.on = v)),
    },
    {
      kind: 'text',
      label: 'Its name',
      hint: 'What the button on the sign-in page says',
      value: o.name,
      placeholder: 'authentik',
      set: (v) => set((x) => (x.sso.name = v)),
    },
    {
      kind: 'text',
      type: 'url',
      label: 'Its address',
      hint: 'It calls this the issuer',
      value: o.issuer,
      placeholder: 'https://auth.example.com/',
      set: (v) => set((x) => (x.sso.issuer = v.trim())),
    },
    { kind: 'text', label: 'Client ID', value: o.clientID, set: (v) => set((x) => (x.sso.clientID = v.trim())) },
    {
      kind: 'text',
      type: 'password',
      label: 'Client secret',
      value: o.secret,
      placeholder: PLACE_SECRET,
      set: (v) => set((x) => (x.sso.secret = v)),
    },
    {
      kind: 'button',
      label: 'Address to send people back to',
      hint: saved.value?.ssoBack,
      button: 'Copy',
      press: () => copy(saved.value?.ssoBack ?? ''),
    },
    newcomerRow(s, (v) => set((x) => (x.sso.newcomer = v))),
    {
      kind: 'button',
      label: 'Link its groups',
      hint: 'Each access group says which groups there belong to it',
      button: 'Access groups',
      press: () => go('/settings/access'),
    },
    {
      kind: 'text',
      label: 'Where it lists groups',
      hint: 'The name of the claim. Keycloak’s roles are in realm_access.roles',
      value: o.claim,
      placeholder: 'groups',
      set: (v) => set((x) => (x.sso.claim = v.trim())),
    },
    {
      kind: 'text',
      label: 'Scopes to ask for as well',
      hint: 'Beside openid, profile and email. Some servers only send groups when asked',
      value: (o.scopes ?? []).join(' '),
      placeholder: 'groups',
      set: (v) => set((x) => (x.sso.scopes = v.trim() ? v.split(' ') : [])),
    },
  ];
}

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
        title: 'Clear all history?',
        text: 'Bars, uptime and activity start again from nothing. This can’t be undone.',
        yes: 'Clear it',
        type: 'history',
      })
    )
      await attempt(async () => {
        await api.clearHistory();
        entries.value = [];
        uptime.value = new Map();
        lookSoon();
      }, 'The history is gone.');
  };
  return [
    {
      tab: 'General',
      rows: [
        {
          kind: 'text',
          type: 'url',
          label: 'Web address',
          hint: 'Used for the links in messages',
          value: v.webAddress,
          placeholder: 'https://chowkidar.example.com',
          set: (x) => set((y) => (y.webAddress = x.trim())),
        },
        {
          kind: 'button',
          label: 'Find the web address for me',
          hint: `It is ${location.origin} here`,
          button: 'Use this one',
          disabled: v.webAddress === location.origin,
          press: () => set((y) => (y.webAddress = location.origin)),
        },
        { kind: 'text', label: 'Name in messages', value: v.name, placeholder: 'Tower', set: (x) => set((y) => (y.name = x)) },
        zoneRow(s),
        { kind: 'length', label: 'Give up on a web request after', value: v.webTimeout, set: (x) => set((y) => (y.webTimeout = x)) },
        { kind: 'count', label: 'Open connections kept ready', value: v.idleConns, min: 1, set: (x) => set((y) => (y.idleConns = x)) },
        { kind: 'count', label: 'Kept ready for each address', value: v.idlePerHost, min: 1, set: (x) => set((y) => (y.idlePerHost = x)) },
        { kind: 'length', label: 'Close an unused one after', value: v.idleFor, set: (x) => set((y) => (y.idleFor = x)) },
      ],
    },
    {
      tab: 'New checks',
      title: 'What a new check starts with',
      rows: [
        { kind: 'length', label: 'Check every', value: n.every, set: (x) => fresh((y) => (y.every = x)) },
        {
          kind: 'count',
          label: 'Fails after this many bad checks',
          value: n.badChecks,
          min: 1,
          set: (x) => fresh((y) => (y.badChecks = x)),
        },
        {
          kind: 'count',
          label: 'Fixed after this many good checks',
          value: n.goodChecks,
          min: 1,
          set: (x) => fresh((y) => (y.goodChecks = x)),
        },
        {
          kind: 'count',
          label: 'Give up fixing after this many tries',
          value: n.maxTries,
          none: 'Never',
          set: (x) => fresh((y) => (y.maxTries = x)),
        },
        {
          kind: 'length',
          label: 'Forget earlier tries after being healthy for',
          hint: 'If an app breaks again sooner, it carries on counting',
          value: n.forgetAfter,
          set: (x) => fresh((y) => (y.forgetAfter = x)),
        },
        { kind: 'length', label: 'Wait after each try', value: n.wait, set: (x) => fresh((y) => (y.wait = x)) },
        { kind: 'length', label: 'Time limit for a fix', value: n.timeout, set: (x) => fresh((y) => (y.timeout = x)) },
      ],
    },
    {
      tab: 'General',
      title: 'Fixing',
      rows: [
        { kind: 'count', label: 'Fixes running side by side', value: v.sideBySide, min: 1, set: (x) => set((y) => (y.sideBySide = x)) },
        {
          kind: 'length',
          label: 'Wait after starting up',
          hint: 'Gives everything time to boot',
          value: v.startDelay,
          none: 'No wait',
          set: (x) => set((y) => (y.startDelay = x)),
        },
      ],
    },
    {
      tab: 'Logins and scripts',
      title: 'Shared by your checks',
      rows: [
        {
          kind: 'button',
          label: 'Saved logins',
          hint: 'For databases and websites. Kept encrypted',
          button: `Manage ${s.logins?.length ?? 0}`,
          press: () => go('/settings/logins'),
        },
        {
          kind: 'button',
          label: 'Scripts',
          hint: 'Files your checks and fixes can run',
          button: `Manage ${s.scripts?.length ?? 0}`,
          press: () => go('/settings/scripts'),
        },
      ],
    },
    {
      tab: 'Data and logs',
      rows: [
        { kind: 'length', label: 'Keep history for', value: d.keepHistory, set: (x) => data((y) => (y.keepHistory = x)) },
        {
          kind: 'button',
          label: 'Back up settings and history',
          hint: 'One file. Keep the secret key with it, or its passwords can’t be opened',
          button: 'Download',
          press: () => location.assign('/api/backup'),
        },
        {
          kind: 'pick',
          label: 'Log detail',
          value: d.logLevel,
          options: options({ info: 'Info', debug: 'Debug', warn: 'Warnings', error: 'Errors' }),
          set: (x) => data((y) => (y.logLevel = x)),
        },
        { kind: 'switch', label: 'Save logs to files', value: d.logToFile, set: (x) => data((y) => (y.logToFile = x)) },
        { kind: 'length', label: 'Keep log files for', value: d.keepLogs, none: 'For ever', set: (x) => data((y) => (y.keepLogs = x)) },
        {
          kind: 'button',
          label: 'Clear all history',
          hint: 'Bars, uptime and activity start again from nothing',
          button: 'Clear it',
          red: true,
          press: clear,
        },
      ],
    },
  ];
}

const PAGES: Page[] = [
  { slug: 'checks', title: 'Checks', intro: 'What Chowkidar watches, and what it does when something fails.' },
  { slug: 'groups', title: 'Groups', intro: 'How apps are gathered on the dashboard. What you choose here always wins.' },
  { slug: 'hosts', title: 'Hosts', intro: 'The Docker machines and Kubernetes clusters whose apps show up on the dashboard.' },
  {
    slug: 'notifications',
    title: 'Notifications',
    intro: 'One message for each problem. It changes as things happen, so you never get a string of them.',
    blocks: messages,
  },
  { slug: 'image-updates', title: 'Image updates', intro: 'How newer versions of your apps are found and installed.', blocks: updates },
  { slug: 'registries', title: 'Registries', intro: 'Where your images come from. Public ones work without being listed here.' },
  { slug: 'maintenance', title: 'Maintenance', intro: 'Times when Chowkidar leaves things alone.' },
  { slug: 'appearance', title: 'Appearance', intro: 'What the dashboard looks like when you open it.', blocks: appearance },
  { slug: 'people', title: 'People', intro: 'Who may come in. People from your sign-in server are added the first time they do.' },
  { slug: 'access', title: 'Access groups', intro: 'What people may do. Everyone is in one of these.' },
  { slug: 'account', title: 'Account', intro: 'Your own sign-in, single sign-on, and keys for other apps.', blocks: account },
  { slug: 'advanced', title: 'Advanced', intro: 'Most people never need these. The defaults are fine.', blocks: advanced },
  {
    slug: 'logins',
    title: 'Saved logins',
    intro: 'Checks of databases and websites sign in with these. Kept encrypted.',
    parent: 'advanced',
  },
  { slug: 'scripts', title: 'Scripts', intro: 'Files that your checks and fixes can run.', parent: 'advanced' },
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
    access: s.signIn.groups?.length ?? 0,
  }[slug];
}
