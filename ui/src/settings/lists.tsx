// The pages that hold a list: hosts, agents, registries, windows, logins, scripts, people and
// access groups.
// Each is a list of cards, and a form that both makes a new one and changes an old one.

import type { JSX } from 'preact';
import { api } from '../api/client';
import type { Agent, Host, Login, Registry, Script, Settings, Trial, Window } from '../api/types';
import { alerts, apps, clock, lookSoon, lost, now, sent, trouble } from '../lib/live';
import { loadSettings, newID } from '../lib/settings';
import { DAY, HOUR, plural } from '../lib/time';
import { attempt, options } from '../parts/controls';
import { Letters } from '../parts/letters';
import { agentOptions, PLACE_SECRET } from './fields';
import { access, people } from './people';
import { type Block, Cards, type Row } from './rows';
import { SERVICES } from './services';
import { Templates } from './templates';
import { fromBox, sayWindow, toBox, windowForm } from './windows';

export interface Card {
  id: string;
  title: string;
  /** One word beside the name, for the one that is used unless another is picked. */
  tag?: string;
  /** What stands under each of the list's headings. */
  cells: (JSX.Element | string)[];
  status: Status;
}

export interface Status {
  text: string;
  tone: 'good' | 'warn' | 'bad' | 'quiet';
}

export interface List<T extends { id: string }> {
  add: string; // the button
  empty?: string; // what to say when there is none
  heads: string[]; // the columns between the name and how it is doing
  remove: string;
  removeText: (item: T) => string;
  of: (s: Settings) => T[];
  put: (s: Settings, list: T[]) => void;
  fresh: (s: Settings) => T;
  card: (item: T, s: Settings) => Card;
  form: (item: T, set: (f: (item: T) => void) => void, s: Settings, isNew: boolean) => Block[];
  /** The button on a card, and in the form. */
  test?: { label: string; run: (item: T) => Promise<Trial>; good: (t: Trial) => string };
  /** For a window: a button that turns it on or off at once. */
  flip?: (item: T) => void;
  /** One more button on a card, for as long as it makes sense. */
  more?: (item: T) => { label: string; press: () => void } | null;
}

const ON: Status = { text: 'Enabled', tone: 'good' },
  OFF: Status = { text: 'Disabled', tone: 'quiet' };

const facts = (t: Trial) =>
  (t.facts ?? []).map((f) => (f.name === 'Apps' ? plural(Number(f.value), 'app') : `${f.name.toLowerCase()} ${f.value}`)).join(', ');

/** A word with its two letters in front. */
const Marked = (p: { badge: JSX.Element; children: string }) => (
  <span class="marked">
    {p.badge}
    {p.children}
  </span>
);

const KIND = [
  { value: '', title: 'Docker', text: 'A single host and its containers', badge: <Letters text="DO" colour="#2478C7" /> },
  { value: 'kubernetes', title: 'Kubernetes', text: 'A cluster and its apps', badge: <Letters text="K8" colour="#4A5BC4" /> },
];
const BY = [
  { value: 'socket', title: 'Socket', text: 'Docker on the local machine', badge: <Letters text="SK" colour="#2478C7" /> },
  { value: 'tls', title: 'TCP with TLS', text: 'Remote host, secured with certificates', badge: <Letters text="TL" colour="#3A7D44" /> },
  { value: 'tcp', title: 'TCP without TLS', text: 'Socket proxy, unencrypted', badge: <Letters text="TC" colour="#5A6C80" /> },
];
const bySocket = (h: Host) => h.address.startsWith('/') || h.address.startsWith('unix:') || h.address.startsWith('npipe:');
const connectBy = (h: Host) => (bySocket(h) ? 'socket' : h.ca || h.cert || h.address.startsWith('https:') || h.skipVerify ? 'tls' : 'tcp');

const CLUSTER_BY = options({ token: 'Token', cert: 'Client certificate' });
const list = (text: string) => text.split(/[\s,]+/).filter(Boolean);

type HostForm = Host & { by?: string };
type SetHost = (f: (h: HostForm) => void) => void;

/** How to reach a Kubernetes cluster, and what may be done there. */
function cluster(h: HostForm, set: SetHost): Row[] {
  const by = h.by ?? (h.cert && !h.token ? 'cert' : 'token'),
    inside = !h.address;
  return [
    {
      kind: 'text',
      label: 'Address',
      hint: 'Leave empty if Chowkidar runs inside this cluster',
      value: h.address,
      placeholder: 'https://192.168.1.10:6443',
      set: (v) => set((x) => (x.address = v.trim())),
    },
    ...(inside
      ? []
      : ([
          {
            kind: 'pick',
            label: 'Authentication',
            value: by,
            options: CLUSTER_BY,
            set: (v) =>
              set((x) => {
                x.by = v;
                Object.assign(x, v === 'token' ? { cert: '', key: '' } : { token: '' });
              }),
          },
          ...(by === 'token'
            ? [
                {
                  kind: 'text',
                  type: 'password',
                  label: 'Token',
                  hint: 'The README includes two roles: read-only, and one that can also restart and update',
                  value: h.token,
                  placeholder: PLACE_SECRET,
                  set: (v: string) => set((x) => (x.token = v.trim())),
                },
              ]
            : pasted(h, set, ['cert', 'key'])),
          ...pasted(h, set, ['ca']),
          {
            kind: 'switch',
            label: 'Skip certificate verification',
            hint: 'For testing only',
            value: h.skipVerify,
            set: (v) => set((x) => (x.skipVerify = v)),
          },
        ] as Row[])),
    {
      kind: 'text',
      label: 'Namespaces',
      hint: 'Comma-separated. Leave empty for all namespaces',
      value: (h.namespaces ?? []).join(', '),
      placeholder: 'media, web',
      set: (v) => set((x) => (x.namespaces = list(v))),
    },
    {
      kind: 'switch',
      label: 'Allow recovery actions',
      hint: 'Kubernetes already restarts crashed apps. When off, checks only notify',
      value: !h.handsOff,
      set: (v) => set((x) => (x.handsOff = !v)),
    },
    {
      kind: 'switch',
      label: 'Update apps managed by other tools',
      hint: 'Argo CD, Flux or Helm may revert the update',
      value: h.takeOver,
      set: (v) => set((x) => (x.takeOver = v)),
    },
  ];
}

/** Boxes to paste certificates in. */
const pasted = (h: HostForm, set: SetHost, which: ('ca' | 'cert' | 'key')[]): Row[] =>
  which.map((k, i) => ({
    kind: 'long',
    label: { ca: 'CA certificate', cert: 'Client certificate', key: 'Client key' }[k],
    hint: i ? '' : 'Paste in PEM format. Stored encrypted',
    value: h[k],
    placeholder: k === 'key' ? '-----BEGIN PRIVATE KEY-----' : '-----BEGIN CERTIFICATE-----',
    set: (v) => set((x) => (x[k] = v)),
  }));

const hosts: List<HostForm> = {
  add: 'Add host',
  heads: ['Type', 'Address', 'Apps'],
  remove: 'Delete host',
  removeText: (h) => `${h.name} is no longer monitored. The host itself isn’t changed.`,
  of: (s) => s.hosts,
  put: (s, l) => (s.hosts = l),
  fresh: () => ({
    id: newID(),
    kind: '',
    name: '',
    off: false,
    address: 'tcp://',
    ca: '',
    cert: '',
    key: '',
    skipVerify: false,
    token: '',
    namespaces: null,
    handsOff: false,
    takeOver: false,
    lookEvery: '10s',
    lookTimeout: '5s',
    offlineAfter: '30s',
    tell: null,
    downText: '',
    backText: '',
    by: 'tls',
  }),
  card: (h) => {
    const n = apps.value.filter((a) => a.host === h.id && !a.kind).length;
    const kind = KIND.find((k) => k.value === h.kind)!;
    return {
      id: h.id,
      title: h.name,
      cells: [
        <Marked badge={kind.badge}>{kind.title}</Marked>,
        h.kind ? h.address || 'Local cluster' : `${h.address}${connectBy(h) === 'tls' ? ', with TLS' : ''}`,
        plural(n, 'app'),
      ],
      status: h.off ? OFF : lost.value[h.id] ? { text: 'Unreachable', tone: 'bad' } : { text: 'Reachable', tone: 'good' },
    };
  },
  form: (h, set, s) => {
    const by = h.by ?? connectBy(h);
    return [
      {
        rows: [
          { kind: 'text', label: 'Name', value: h.name, placeholder: 'For example Server 1', set: (v) => set((x) => (x.name = v)) },
          {
            kind: 'wide',
            label: 'Type',
            body: () => (
              <Cards
                label="Type"
                value={h.kind}
                options={KIND}
                pick={(v) =>
                  set((x) => {
                    const k8s = v === 'kubernetes';
                    Object.assign(x, {
                      kind: v,
                      by: undefined,
                      address: k8s ? 'https://' : 'tcp://',
                      ca: '',
                      cert: '',
                      key: '',
                      token: '',
                      skipVerify: false,
                      handsOff: k8s,
                      takeOver: false,
                      lookEvery: k8s ? '30s' : '10s',
                      lookTimeout: k8s ? '15s' : '5s',
                    });
                  })
                }
              />
            ),
          },
          ...(h.kind
            ? cluster(h, set)
            : ([
                {
                  kind: 'wide',
                  label: 'Connection',
                  body: () => (
                    <Cards
                      label="Connection"
                      value={by}
                      options={BY}
                      pick={(v) =>
                        set((x) => {
                          x.by = v;
                          x.address = v === 'socket' ? '/var/run/docker.sock' : bySocket(x) ? 'tcp://' : x.address;
                          if (v !== 'tls') Object.assign(x, { ca: '', cert: '', key: '', skipVerify: false });
                        })
                      }
                    />
                  ),
                },
                {
                  kind: 'text',
                  label: 'Address',
                  value: h.address,
                  placeholder: by === 'tls' ? 'tcp://edge:2376' : 'tcp://socket-proxy:2375',
                  set: (v) => set((x) => (x.address = v.trim())),
                },
                ...(by === 'tls' ? pasted(h, set, ['ca', 'cert', 'key']) : []),
                ...(by === 'tls'
                  ? [
                      {
                        kind: 'switch',
                        label: 'Skip certificate verification',
                        hint: 'For testing only',
                        value: h.skipVerify,
                        set: (v) => set((x) => (x.skipVerify = v)),
                      } as Row,
                    ]
                  : []),
              ] as Row[])),
          {
            kind: 'many',
            label: 'Notification agents',
            hint: 'Notified when the host goes offline and recovers',
            none: 'Same as its checks',
            value: h.tell ?? [],
            options: agentOptions(s),
            set: (v) => set((x) => (x.tell = v)),
          },
          { kind: 'switch', label: 'Enabled', value: !h.off, set: (v) => set((x) => (x.off = !v)) },
        ],
      },
      {
        title: 'Polling',
        folded: true,
        rows: [
          { kind: 'length', label: 'Polling interval', value: h.lookEvery, set: (v) => set((x) => (x.lookEvery = v)) },
          { kind: 'length', label: 'Response timeout', value: h.lookTimeout, set: (v) => set((x) => (x.lookTimeout = v)) },
        ],
      },
      {
        title: 'Offline notifications',
        folded: true,
        rows: [
          {
            kind: 'length',
            label: 'Offline threshold',
            hint: 'Prevents notifications for brief interruptions',
            value: h.offlineAfter,
            set: (v) => set((x) => (x.offlineAfter = v)),
          },
          {
            kind: 'text',
            label: 'Offline message',
            value: h.downText,
            placeholder: '{{.HostName}} has gone offline',
            set: (v) => set((x) => (x.downText = v)),
          },
          {
            kind: 'text',
            label: 'Recovery message',
            value: h.backText,
            placeholder: '{{.HostName}} is back online',
            set: (v) => set((x) => (x.backText = v)),
          },
        ],
      },
    ];
  },
  test: { label: 'Test', run: ({ by: _, ...h }) => api.tryHost(h), good: (t) => `Connection successful: ${facts(t)}` },
};

const day = (at: string | null) => (at ? Date.parse(at) : 0);

/** When a pause that starts now is over. */
function pauseEnd(kind: string): Date {
  const t = new Date();
  if (kind === 'midnight') return new Date(t.getFullYear(), t.getMonth(), t.getDate() + 1);
  if (kind === 'month') return new Date(t.getFullYear(), t.getMonth() + 1, 1);
  return new Date(t.getTime() + ({ hour: HOUR, day: DAY, week: 7 * DAY }[kind] ?? HOUR));
}

const Badge = ({ service }: { service: string }) => {
  const s = SERVICES[service];
  return s ? <Letters text={s.badge} colour={s.colour} /> : null;
};

const pausedNow = (a: Agent) => day(a.pausedUntil) > Date.now();

const agents: List<Agent> = {
  add: 'Add agent',
  heads: ['Service', 'Used by', 'Messages today'],
  empty: `No notification agents yet. Add one for ${Object.values(SERVICES)
    .map((x) => x.name)
    .slice(0, -1)
    .join(', ')} or a webhook.`,
  remove: 'Delete agent',
  removeText: (a) => `Checks no longer notify ${a.name}.`,
  of: (s) => s.agents ?? [],
  put: (s, l) => {
    s.agents = l;
    const left = new Set(l.map((a) => a.id)),
      only = (ids: string[] | null) => ids?.filter((id) => left.has(id)) ?? null;
    for (const x of [...(s.checks ?? []), ...s.hosts]) x.tell = only(x.tell);
    s.messages.startTell = only(s.messages.startTell);
  },
  fresh: (s) => ({
    id: newID(),
    name: '',
    service: 'telegram',
    details: {},
    off: false,
    everyCheck: !(s.agents ?? []).length,
    level: '',
    burstLimit: 0,
    burstWindow: '5m',
    dailyLimit: 0,
    dropQuietly: false,
    pauseOnFull: true,
    pausedUntil: null,
    wording: null,
  }),
  more: (a) =>
    pausedNow(a) || trouble.value[a.id]?.startsWith('Paused')
      ? {
          label: 'Resume',
          press: () =>
            attempt(async () => {
              alerts.value = await api.pauseAgent(a.id, null);
              await loadSettings();
            }, `${a.name} resumed.`).then(lookSoon),
        }
      : null,
  card: (a, s) => {
    const n = sent.value[a.id] ?? 0,
      used = (s.checks ?? []).filter((c) => c.tell?.includes(a.id)).length,
      why = trouble.value[a.id];
    const until = pausedNow(a) ? `Paused until ${clock.value.when(day(a.pausedUntil), now.value)}` : '';
    return {
      id: a.id,
      title: a.name,
      tag: a.everyCheck ? 'Default' : undefined,
      cells: [
        <Marked badge={<Badge service={a.service} />}>{SERVICES[a.service]?.name ?? a.service}</Marked>,
        a.everyCheck ? 'Every check' : plural(used, 'check'),
        a.dailyLimit ? `${n} of ${a.dailyLimit}` : `${n}, no limit`,
      ],
      status: a.off ? OFF : why ? { text: why, tone: 'bad' } : until ? { text: until, tone: 'warn' } : ON,
    };
  },
  form: (a, set, _, isNew) => {
    const service = SERVICES[a.service];
    const fields = (service?.fields ?? [])
      .filter((f) => !f.when || f.when(a.details))
      .map((f): Row => {
        const value = a.details[f.name] ?? '',
          put = (v: string) => set((x) => (x.details[f.name] = v)),
          base = { label: f.label, hint: f.hint };
        if (f.yes) return { ...base, kind: 'switch', value: value === 'true', set: (v) => put(v ? 'true' : '') };
        if (f.options) return { ...base, kind: 'pick', value, options: f.options, set: put };
        if (f.long) return { ...base, kind: 'long', value, set: put };
        return {
          ...base,
          kind: 'text',
          type: f.secret ? 'password' : 'text',
          value,
          placeholder: f.placeholder ?? (f.secret ? PLACE_SECRET : ''),
          set: put,
        };
      });
    const until = pausedNow(a) ? 'kept' : '';
    return [
      {
        tab: 'Setup',
        rows: [
          ...(isNew || !service
            ? [
                {
                  kind: 'wide',
                  label: 'Service',
                  hint: service ? '' : 'The previous service is no longer available. Select another',
                  body: () => (
                    <Cards
                      label="Service"
                      value={a.service}
                      options={Object.entries(SERVICES).map(([value, x]) => ({
                        value,
                        title: x.name,
                        text: x.about,
                        badge: <Badge service={value} />,
                      }))}
                      pick={(v) =>
                        set((x) => {
                          x.service = v;
                          x.details = {};
                        })
                      }
                    />
                  ),
                } as Row,
              ]
            : []),
          {
            kind: 'text',
            label: 'Name',
            value: a.name,
            placeholder: `For example ${service?.name ?? 'Telegram'} alerts`,
            set: (v) => set((x) => (x.name = v)),
          },
          ...fields,
          { kind: 'switch', label: 'Enabled', value: !a.off, set: (v) => set((x) => (x.off = !v)) },
          {
            kind: 'switch',
            label: 'Use for all checks',
            hint: 'Individual checks can use additional agents',
            value: a.everyCheck,
            set: (v) => set((x) => (x.everyCheck = v)),
          },
          {
            kind: 'pick',
            label: 'Pause',
            value: until,
            options: [
              { value: '', label: 'Not paused' },
              ...(until ? [{ value: 'kept', label: `Until ${clock.value.when(day(a.pausedUntil), now.value)}` }] : []),
              { value: 'hour', label: 'For 1 hour' },
              { value: 'day', label: 'For 24 hours' },
              { value: 'week', label: 'For 7 days' },
              { value: 'midnight', label: 'Until midnight' },
              { value: 'month', label: 'Until the end of the month' },
            ],
            set: (v) => set((x) => (x.pausedUntil = v === 'kept' ? x.pausedUntil : v ? pauseEnd(v).toISOString() : null)),
          },
          ...(until
            ? [
                {
                  kind: 'text',
                  type: 'datetime-local',
                  label: 'Paused until',
                  hint: 'In your local time',
                  value: toBox(a.pausedUntil),
                  set: (v) => v && set((x) => (x.pausedUntil = fromBox(v))),
                } as Row,
              ]
            : []),
        ],
      },
      {
        tab: 'Delivery',
        rows: [
          {
            kind: 'pick',
            label: 'Notification level',
            value: a.level,
            options: options({
              '': 'Default',
              needed: 'Action required only',
              problems: 'All problems',
              everything: 'All activity',
              summary: 'Daily summary only',
            }),
            set: (v) => set((x) => (x.level = v)),
          },
          {
            kind: 'count',
            label: 'Burst limit',
            hint: 'Messages that require action are always sent',
            value: a.burstLimit,
            none: 'No limit',
            set: (v) => set((x) => (x.burstLimit = v)),
          },
          ...(a.burstLimit
            ? [{ kind: 'length', label: 'Burst period', value: a.burstWindow, set: (v) => set((x) => (x.burstWindow = v)) } as Row]
            : []),
          { kind: 'count', label: 'Daily limit', value: a.dailyLimit, none: 'No limit', set: (v) => set((x) => (x.dailyLimit = v)) },
          {
            kind: 'pick',
            label: 'When a limit is reached',
            value: a.dropQuietly ? 'drop' : 'pause',
            options: options({ pause: 'Pause the agent and raise an alert', drop: 'Discard further messages' }),
            set: (v) => set((x) => (x.dropQuietly = v === 'drop')),
          },
          {
            kind: 'switch',
            label: 'Pause when the service reports a rate limit',
            value: a.pauseOnFull,
            set: (v) => set((x) => (x.pauseOnFull = v)),
          },
        ],
      },
      {
        tab: 'Message templates',
        rows: [
          {
            kind: 'wide',
            label: 'Custom messages',
            hint: 'Fields left empty use the default text',
            body: () => <Templates agent={a} set={set} />,
          },
        ],
      },
    ];
  },
  test: { label: 'Send test', run: api.tryAgent, good: () => 'Test message sent.' },
};

const uses = (address: string) => {
  const host = address.replace(/^https?:\/\//, '').replace(/\/$/, '');
  return apps.value.filter(
    (a) => (a.image.includes('/') && /[.:]/.test(a.image.split('/')[0]!) ? a.image.split('/')[0] : 'docker.io') === host,
  ).length;
};

const registries: List<Registry> = {
  add: 'Add registry',
  heads: ['Address', 'Account'],
  remove: 'Delete registry',
  removeText: (r) => `Only public images from ${r.address} can be checked for updates.`,
  of: (s) => s.registries ?? [],
  put: (s, l) => (s.registries = l),
  fresh: () => ({
    id: newID(),
    name: '',
    address: apps.value.find((a) => a.update?.noLogin)?.update?.noLogin ?? '',
    user: '',
    password: '',
    skipVerify: false,
  }),
  card: (r) => ({
    id: r.id,
    title: r.name || r.address,
    cells: [r.address, r.user || (r.password ? 'Token' : 'Anonymous')],
    status: { text: plural(uses(r.address), 'app'), tone: 'quiet' },
  }),
  form: (r, set) => [
    {
      rows: [
        { kind: 'text', label: 'Name', value: r.name, placeholder: 'For example Company registry', set: (v) => set((x) => (x.name = v)) },
        {
          kind: 'text',
          label: 'Address',
          hint: 'The host part of the image name, used to match apps to this registry',
          value: r.address,
          placeholder: 'registry.example.com',
          set: (v) => set((x) => (x.address = v.trim())),
        },
        { kind: 'text', label: 'Username', hint: 'A read-only account is sufficient', value: r.user, set: (v) => set((x) => (x.user = v)) },
        {
          kind: 'text',
          type: 'password',
          label: 'Password or token',
          value: r.password,
          placeholder: PLACE_SECRET,
          set: (v) => set((x) => (x.password = v)),
        },
        {
          kind: 'switch',
          label: 'Skip certificate verification',
          hint: 'For testing only',
          value: r.skipVerify,
          set: (v) => set((x) => (x.skipVerify = v)),
        },
      ],
    },
  ],
  test: { label: 'Test', run: api.tryRegistry, good: () => 'Sign-in successful.' },
};

const windows: List<Window> = {
  add: 'Add window',
  heads: ['Schedule', 'Scope'],
  remove: 'Delete window',
  removeText: (w) => `Monitoring is no longer paused during ${w.title}.`,
  of: (s) => s.windows ?? [],
  put: (s, l) => (s.windows = l),
  fresh: (s) => ({
    id: newID(),
    title: '',
    active: true,
    everything: true,
    strategy: 'recur-day-of-week',
    onStart: 'allow-finish',
    recurWeekly: { weekdays: [0], timeOfDay: '02:00', durationMinutes: 60 },
    timezone: s.server.scheduleZone,
    createdAt: new Date().toISOString(),
    updatedAt: new Date().toISOString(),
  }),
  card: (w, s) => {
    const names = w.everything
      ? ['All apps']
      : [
          ...(w.dockerHostIDs ?? []).map((id) => s.hosts.find((h) => h.id === id)?.name ?? '?'),
          ...(w.jobIDs ?? []).map((id) => s.checks?.find((c) => c.id === id)?.name ?? '?'),
        ];
    return { id: w.id, title: w.title, cells: [sayWindow(w, clock.value, now.value), names.join(', ')], status: w.active ? ON : OFF };
  },
  form: windowForm,
  flip: (w) => {
    w.active = !w.active;
    w.updatedAt = new Date().toISOString();
  },
};

const logins: List<Login> = {
  add: 'Add credentials',
  heads: ['Username'],
  remove: 'Delete credentials',
  removeText: (l) => `Assign other credentials to the checks that use ${l.name} first.`,
  of: (s) => s.logins ?? [],
  put: (s, l) => (s.logins = l),
  fresh: () => ({ id: newID(), name: '', user: '', password: '' }),
  card: (l, s) => ({
    id: l.id,
    title: l.name,
    cells: [l.user || 'Token'],
    status: { text: `Used by ${plural((s.checks ?? []).filter((c) => c.target.login === l.id).length, 'check')}`, tone: 'quiet' },
  }),
  form: (l, set) => [
    {
      rows: [
        {
          kind: 'text',
          label: 'Name',
          hint: 'Shown when selecting credentials in a check',
          value: l.name,
          placeholder: 'For example orders, read-only',
          set: (v) => set((x) => (x.name = v)),
        },
        { kind: 'text', label: 'Username', hint: 'Leave empty when using a token', value: l.user, set: (v) => set((x) => (x.user = v)) },
        {
          kind: 'text',
          type: 'password',
          label: 'Password or token',
          value: l.password,
          placeholder: PLACE_SECRET,
          set: (v) => set((x) => (x.password = v)),
        },
      ],
    },
  ],
};

const scripts: List<Script> = {
  add: 'Add script',
  heads: ['File path'],
  remove: 'Delete script',
  removeText: (x) => `${x.name} is no longer available in checks. The file isn’t deleted.`,
  of: (s) => s.scripts ?? [],
  put: (s, l) => (s.scripts = l),
  fresh: () => ({ id: newID(), name: '', path: '/config/scripts/', off: false }),
  card: (x) => ({ id: x.id, title: x.name, cells: [x.path], status: x.off ? OFF : ON }),
  form: (x, set) => [
    {
      rows: [
        {
          kind: 'text',
          label: 'Name',
          value: x.name,
          placeholder: 'For example Restart the VPN',
          set: (v) => set((y) => (y.name = v)),
        },
        {
          kind: 'text',
          label: 'File path',
          hint: 'Path inside the Chowkidar container',
          value: x.path,
          set: (v) => set((y) => (y.path = v.trim())),
        },
        { kind: 'switch', label: 'Available in checks', value: !x.off, set: (v) => set((y) => (y.off = !v)) },
      ],
    },
  ],
  test: { label: 'Dry run', run: (x) => api.tryScript('', '', runFile(x.path)), good: (t) => t.output.trim().split('\n').pop() || t.why },
};

/** A check's script that hands over to a file. */
export const runFile = (path: string) => `#!/usr/bin/env bash\nexec '${path.replaceAll("'", `'\\''`)}' "$@"\n`;

/** Every list page, by its address. */
export const LISTS = {
  people,
  access,
  hosts,
  notifications: agents,
  registries,
  maintenance: windows,
  logins,
  scripts,
} as unknown as Record<string, List<{ id: string }>>;
