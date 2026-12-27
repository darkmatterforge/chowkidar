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

const ON: Status = { text: 'On', tone: 'good' },
  OFF: Status = { text: 'Off', tone: 'quiet' };

const facts = (t: Trial) =>
  (t.facts ?? []).map((f) => (f.name === 'Apps' ? plural(Number(f.value), 'app') : `${f.name.toLowerCase()} ${f.value}`)).join(', ');

/** Two letters on a colour, to know a choice by. */
const Letters = (p: { text: string; colour: string }) => (
  <span class="service" style={{ background: p.colour }} aria-hidden="true">
    {p.text}
  </span>
);

/** A word with its two letters in front. */
const Marked = (p: { badge: JSX.Element; children: string }) => (
  <span class="marked">
    {p.badge}
    {p.children}
  </span>
);

const KIND = [
  { value: '', title: 'Docker', text: 'One server and its containers', badge: <Letters text="DO" colour="#2478C7" /> },
  { value: 'kubernetes', title: 'Kubernetes', text: 'A cluster and its apps', badge: <Letters text="K8" colour="#4A5BC4" /> },
];
const BY = [
  { value: 'socket', title: 'Socket', text: 'Docker on the same server', badge: <Letters text="SK" colour="#2478C7" /> },
  { value: 'tls', title: 'TCP with TLS', text: 'Another server, with certificates', badge: <Letters text="TL" colour="#3A7D44" /> },
  { value: 'tcp', title: 'TCP without TLS', text: 'A socket proxy', badge: <Letters text="TC" colour="#5A6C80" /> },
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
      hint: 'Leave it empty when Chowkidar runs inside this cluster',
      value: h.address,
      placeholder: 'https://192.168.1.10:6443',
      set: (v) => set((x) => (x.address = v.trim())),
    },
    ...(inside
      ? []
      : ([
          {
            kind: 'pick',
            label: 'Sign in with',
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
                  hint: 'The README has two ready-made ones: one that only looks, and one that can also restart and update',
                  value: h.token,
                  placeholder: PLACE_SECRET,
                  set: (v: string) => set((x) => (x.token = v.trim())),
                },
              ]
            : pasted(h, set, ['cert', 'key'])),
          ...pasted(h, set, ['ca']),
          {
            kind: 'switch',
            label: 'Skip the certificate check',
            hint: 'Only for testing',
            value: h.skipVerify,
            set: (v) => set((x) => (x.skipVerify = v)),
          },
        ] as Row[])),
    {
      kind: 'text',
      label: 'Only these namespaces',
      hint: 'Separated by commas. Empty means all of them',
      value: (h.namespaces ?? []).join(', '),
      placeholder: 'media, web',
      set: (v) => set((x) => (x.namespaces = list(v))),
    },
    {
      kind: 'switch',
      label: 'Let checks fix things here',
      hint: 'Kubernetes restarts a crashed app by itself, so most people leave this off and are only told',
      value: !h.handsOff,
      set: (v) => set((x) => (x.handsOff = !v)),
    },
    {
      kind: 'switch',
      label: 'Update apps that another tool looks after',
      hint: 'Argo CD, Flux or Helm may put the old version back',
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
    hint: i ? '' : 'Paste it here. It is kept encrypted',
    value: h[k],
    placeholder: k === 'key' ? '-----BEGIN PRIVATE KEY-----' : '-----BEGIN CERTIFICATE-----',
    set: (v) => set((x) => (x[k] = v)),
  }));

const hosts: List<HostForm> = {
  add: 'Add a host',
  heads: ['Type', 'Address', 'Apps'],
  remove: 'Remove this host',
  removeText: (h) => `Chowkidar stops watching ${h.name}. Nothing on it changes.`,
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
        h.kind ? h.address || 'The cluster Chowkidar runs in' : `${h.address}${connectBy(h) === 'tls' ? ', with TLS' : ''}`,
        plural(n, 'app'),
      ],
      status: h.off ? OFF : lost.value[h.id] ? { text: 'Can’t be reached', tone: 'bad' } : { text: 'Reachable', tone: 'good' },
    };
  },
  form: (h, set, s) => {
    const by = h.by ?? connectBy(h);
    return [
      {
        rows: [
          { kind: 'text', label: 'Name', value: h.name, placeholder: 'For example Tower', set: (v) => set((x) => (x.name = v)) },
          {
            kind: 'wide',
            label: 'What it is',
            body: () => (
              <Cards
                label="What it is"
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
                  label: 'Connect by',
                  body: () => (
                    <Cards
                      label="Connect by"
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
                        label: 'Skip the certificate check',
                        hint: 'Only for testing',
                        value: h.skipVerify,
                        set: (v) => set((x) => (x.skipVerify = v)),
                      } as Row,
                    ]
                  : []),
              ] as Row[])),
          {
            kind: 'many',
            label: 'Tell these agents',
            hint: 'When it goes offline, and when it’s back',
            none: 'Whoever its checks tell',
            value: h.tell ?? [],
            options: agentOptions(s),
            set: (v) => set((x) => (x.tell = v)),
          },
          { kind: 'switch', label: 'Watch this host', value: !h.off, set: (v) => set((x) => (x.off = !v)) },
        ],
      },
      {
        title: 'How often it looks',
        folded: true,
        rows: [
          { kind: 'length', label: 'Look at its apps every', value: h.lookEvery, set: (v) => set((x) => (x.lookEvery = v)) },
          { kind: 'length', label: 'Wait for an answer for', value: h.lookTimeout, set: (v) => set((x) => (x.lookTimeout = v)) },
        ],
      },
      {
        title: 'Messages when it can’t be reached',
        folded: true,
        rows: [
          {
            kind: 'length',
            label: 'Call it offline after',
            hint: 'Avoids a message for a short blip',
            value: h.offlineAfter,
            set: (v) => set((x) => (x.offlineAfter = v)),
          },
          {
            kind: 'text',
            label: 'Message when it goes offline',
            value: h.downText,
            placeholder: '{{.HostName}} has gone offline',
            set: (v) => set((x) => (x.downText = v)),
          },
          {
            kind: 'text',
            label: 'Message when it’s back',
            value: h.backText,
            placeholder: '{{.HostName}} is back',
            set: (v) => set((x) => (x.backText = v)),
          },
        ],
      },
    ];
  },
  test: { label: 'Test', run: ({ by: _, ...h }) => api.tryHost(h), good: (t) => `It works: ${facts(t)}` },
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
  add: 'Add an agent',
  heads: ['Service', 'Used by', 'Messages in a day'],
  empty: `Nobody is told yet. Add an agent for ${Object.values(SERVICES)
    .map((x) => x.name)
    .slice(0, -1)
    .join(', ')} or a webhook, then send it a test.`,
  remove: 'Remove this agent',
  removeText: (a) => `Checks that tell ${a.name} no longer do.`,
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
            }, `${a.name} can send again.`).then(lookSoon),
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
                  hint: service ? '' : 'The one it had is no longer there, so pick another',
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
            placeholder: `For example ${service?.name ?? 'Telegram'} – me`,
            set: (v) => set((x) => (x.name = v)),
          },
          ...fields,
          { kind: 'switch', label: 'Turned on', value: !a.off, set: (v) => set((x) => (x.off = !v)) },
          {
            kind: 'switch',
            label: 'Use it for every check',
            hint: 'You can still pick others for a single check',
            value: a.everyCheck,
            set: (v) => set((x) => (x.everyCheck = v)),
          },
          {
            kind: 'pick',
            label: 'Pause it',
            value: until,
            options: [
              { value: '', label: 'Not paused' },
              ...(until ? [{ value: 'kept', label: `Until ${clock.value.when(day(a.pausedUntil), now.value)}` }] : []),
              { value: 'hour', label: 'For 1 hour' },
              { value: 'day', label: 'For 24 hours' },
              { value: 'week', label: 'For a week' },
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
                  hint: 'In your own time',
                  value: toBox(a.pausedUntil),
                  set: (v) => v && set((x) => (x.pausedUntil = fromBox(v))),
                } as Row,
              ]
            : []),
        ],
      },
      {
        tab: 'What it gets',
        rows: [
          {
            kind: 'pick',
            label: 'What it gets',
            value: a.level,
            options: options({
              '': 'Same as for all',
              needed: 'Only when I’m needed',
              problems: 'Every problem',
              everything: 'Everything',
              summary: 'Daily summary only',
            }),
            set: (v) => set((x) => (x.level = v)),
          },
          {
            kind: 'count',
            label: 'Most at once',
            hint: 'Messages that need you are always sent',
            value: a.burstLimit,
            none: 'No limit',
            set: (v) => set((x) => (x.burstLimit = v)),
          },
          ...(a.burstLimit
            ? [{ kind: 'length', label: 'Counted over', value: a.burstWindow, set: (v) => set((x) => (x.burstWindow = v)) } as Row]
            : []),
          { kind: 'count', label: 'Most in a day', value: a.dailyLimit, none: 'No limit', set: (v) => set((x) => (x.dailyLimit = v)) },
          {
            kind: 'pick',
            label: 'When it hits a limit',
            value: a.dropQuietly ? 'drop' : 'pause',
            options: options({ pause: 'Pause it and show it on the bell', drop: 'Drop the rest quietly' }),
            set: (v) => set((x) => (x.dropQuietly = v === 'drop')),
          },
          {
            kind: 'switch',
            label: 'Pause it if the service says it’s had too many',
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
            label: 'Your own words',
            hint: 'For each kind of message. What you leave empty keeps Chowkidar’s words',
            body: () => <Templates agent={a} set={set} />,
          },
        ],
      },
    ];
  },
  test: { label: 'Send a test', run: api.tryAgent, good: () => 'Sent. Did it arrive?' },
};

const uses = (address: string) => {
  const host = address.replace(/^https?:\/\//, '').replace(/\/$/, '');
  return apps.value.filter(
    (a) => (a.image.includes('/') && /[.:]/.test(a.image.split('/')[0]!) ? a.image.split('/')[0] : 'docker.io') === host,
  ).length;
};

const registries: List<Registry> = {
  add: 'Add a registry',
  heads: ['Address', 'Signed in as'],
  remove: 'Remove this registry',
  removeText: (r) => `Apps from ${r.address} can then be checked only if their images are public.`,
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
    cells: [r.address, r.user || (r.password ? 'A token' : 'Nobody, it’s public')],
    status: { text: plural(uses(r.address), 'app'), tone: 'quiet' },
  }),
  form: (r, set) => [
    {
      rows: [
        { kind: 'text', label: 'Name', value: r.name, placeholder: 'For example Harbor', set: (v) => set((x) => (x.name = v)) },
        {
          kind: 'text',
          label: 'Address',
          hint: 'The first part of the image’s name. It’s how an app is matched to its login',
          value: r.address,
          placeholder: 'registry.example.com',
          set: (v) => set((x) => (x.address = v.trim())),
        },
        { kind: 'text', label: 'Username', hint: 'A read-only account is enough', value: r.user, set: (v) => set((x) => (x.user = v)) },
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
          label: 'Skip the certificate check',
          hint: 'Only for testing',
          value: r.skipVerify,
          set: (v) => set((x) => (x.skipVerify = v)),
        },
      ],
    },
  ],
  test: { label: 'Test', run: api.tryRegistry, good: () => 'It accepted the login.' },
};

const windows: List<Window> = {
  add: 'Add a window',
  heads: ['When', 'Leaves alone'],
  remove: 'Remove this window',
  removeText: (w) => `Chowkidar no longer holds back during ${w.title}.`,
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
      ? ['Everything']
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
  add: 'Add a login',
  heads: ['Username'],
  remove: 'Remove this login',
  removeText: (l) => `Checks that sign in with ${l.name} must be given another first.`,
  of: (s) => s.logins ?? [],
  put: (s, l) => (s.logins = l),
  fresh: () => ({ id: newID(), name: '', user: '', password: '' }),
  card: (l, s) => ({
    id: l.id,
    title: l.name,
    cells: [l.user || 'A token'],
    status: { text: `Used by ${plural((s.checks ?? []).filter((c) => c.target.login === l.id).length, 'check')}`, tone: 'quiet' },
  }),
  form: (l, set) => [
    {
      rows: [
        {
          kind: 'text',
          label: 'Name',
          hint: 'How you’ll find it in a check',
          value: l.name,
          placeholder: 'For example orders, read-only',
          set: (v) => set((x) => (x.name = v)),
        },
        { kind: 'text', label: 'Username', hint: 'Leave it empty for a token', value: l.user, set: (v) => set((x) => (x.user = v)) },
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
  add: 'Add a script',
  heads: ['File'],
  remove: 'Remove this script',
  removeText: (x) => `${x.name} is no longer offered in checks. The file itself stays.`,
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
          placeholder: 'For example Heal the download client',
          set: (v) => set((y) => (y.name = v)),
        },
        {
          kind: 'text',
          label: 'File',
          hint: 'Where it is inside Chowkidar’s own container',
          value: x.path,
          set: (v) => set((y) => (y.path = v.trim())),
        },
        { kind: 'switch', label: 'Offer it in checks', value: !x.off, set: (v) => set((y) => (y.off = !v)) },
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
