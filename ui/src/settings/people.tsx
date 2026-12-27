// The users, their groups, and how single sign-on puts people into those.

import type { AccessGroup, May, Person, Settings } from '../api/types';
import { hello } from '../lib/live';
import { newID } from '../lib/settings';
import { plural } from '../lib/time';
import { options } from '../parts/controls';
import { PLACE_SECRET, savedSettings } from './fields';
import type { List, Status } from './lists';
import { type Block, Cards, type Row } from './rows';

const LEVELS: { value: May; title: string; text: string }[] = [
  { value: 'look', title: 'View', text: 'See the dashboard, every app and its history.' },
  { value: 'act', title: 'Operate', text: 'View, and restart, stop, pause and update apps.' },
  { value: 'everything', title: 'Full access', text: 'Operate, and change the settings and the users.' },
];

const signOn = (s: Settings) => s.signIn.sso.name || 'Single sign-on';
const groupsOf = (s: Settings) => s.signIn.groups ?? [];
const groupOptions = (s: Settings) => groupsOf(s).map((g) => ({ value: g.id, label: g.name || 'Unnamed' }));
const nameOfGroup = (s: Settings, id: string) => groupsOf(s).find((g) => g.id === id)?.name ?? 'No group';

const status = (p: Person): Status =>
  p.off
    ? { text: 'Disabled', tone: 'quiet' }
    : p.id === hello.value?.me?.id
      ? { text: 'You', tone: 'good' }
      : { text: 'Active', tone: 'good' };

const hasPassword = (id: string) => !!savedSettings().signIn.people?.find((p) => p.id === id)?.password;
const waysIn = (p: Person, s: Settings) => [p.password && 'Password', p.issuer && signOn(s)].filter(Boolean).join(', ');

export const people: List<Person> = {
  add: 'Add user',
  empty: 'No users yet.',
  heads: ['Group', 'Sign-in method'],
  remove: 'Delete user',
  removeText: (p) =>
    p.issuer
      ? 'The user is signed out immediately. If your identity provider still allows them, the account is created again at their next sign-in. Disable the user instead to block access.'
      : 'The user is signed out immediately and can no longer sign in.',
  of: (s) => s.signIn.people ?? [],
  put: (s, l) => (s.signIn.people = l),
  fresh: (s) => ({
    id: newID(),
    name: '',
    group: groupsOf(s).find((g) => g.may === 'look')?.id ?? groupsOf(s)[0]?.id ?? '',
    off: false,
    made: new Date().toISOString(),
    password: '',
    issuer: '',
    linked: false,
  }),
  card: (p, s) => ({ id: p.id, title: p.name, cells: [nameOfGroup(s, p.group), waysIn(p, s)], status: status(p) }),
  flip: (p) => (p.off = !p.off),
  form: (p, set, s, isNew) => {
    const own: Row[] =
      !isNew && !hasPassword(p.id)
        ? []
        : [
            { kind: 'text', label: 'Username', value: p.name, set: (v) => set((x) => (x.name = v)) },
            {
              kind: 'text',
              type: 'password',
              label: isNew ? 'Password' : 'New password',
              hint: isNew ? 'At least 8 characters. The user can change it later' : 'Changing it signs the user out everywhere',
              value: p.password,
              set: (v) => set((x) => (x.password = v)),
            },
          ];
    const group: Row = p.linked
      ? {
          kind: 'button',
          label: 'Group',
          hint: `Managed by ${signOn(s)}, through the group mapping`,
          button: nameOfGroup(s, p.group),
          press: () => undefined,
          disabled: true,
        }
      : {
          kind: 'pick',
          label: 'Group',
          hint: 'Determines the user’s access level',
          value: p.group,
          options: groupOptions(s),
          set: (v) => set((x) => (x.group = v)),
        };
    return [{ rows: [...own, group, { kind: 'switch', label: 'Active', value: !p.off, set: (v) => set((x) => (x.off = !v)) }] }];
  },
};

export const access: List<AccessGroup> = {
  add: 'Add group',
  heads: ['Access level', 'SSO groups'],
  remove: 'Delete group',
  removeText: () => 'Move its users to another group first.',
  of: groupsOf,
  put: (s, l) => (s.signIn.groups = l),
  fresh: () => ({ id: newID(), name: '', may: 'look', from: [] }),
  card: (g, s) => ({
    id: g.id,
    title: g.name,
    cells: [LEVELS.find((l) => l.value === g.may)?.title ?? g.may, g.from?.join(', ') || 'None'],
    status: {
      text: plural((s.signIn.people ?? []).filter((p) => p.group === g.id).length, 'user'),
      tone: 'quiet',
    },
  }),
  form: (g, set) => [
    {
      rows: [
        { kind: 'text', label: 'Name', value: g.name, placeholder: 'For example Family', set: (v) => set((x) => (x.name = v)) },
        {
          kind: 'wide',
          label: 'Access level',
          body: () => <Cards label="Access level" value={g.may} options={LEVELS} pick={(v) => set((x) => (x.may = v as May))} />,
        },
      ],
    },
  ],
};

/** One line for each group: which groups of the identity provider belong to it. */
const mappingRows = (s: Settings, set: Change): Row[] =>
  groupsOf(s).map((g) => ({
    kind: 'text',
    label: g.name,
    hint: 'Provider groups that map to this one, separated by commas',
    value: (g.from ?? []).join(','),
    placeholder: 'admins',
    set: (v) =>
      set((x) => {
        const it = x.groups?.find((y) => y.id === g.id);
        if (it) it.from = v.trim() ? v.split(',') : [];
      }),
  }));

type Change = (f: (x: Settings['signIn']) => void) => void;

/** Any OpenID Connect provider: where it is, and which of its groups belong to which of ours. */
export function signOnBlocks(s: Settings, set: Change, back: string, copyBack: () => void): Block[] {
  const o = s.signIn.sso;
  return [
    {
      title: 'Identity provider',
      rows: [
        {
          kind: 'switch',
          label: 'Enable single sign-on',
          hint: 'Works with any OpenID Connect provider. Password sign-in stays available',
          value: o.on,
          set: (v) => set((x) => (x.sso.on = v)),
        },
        {
          kind: 'text',
          label: 'Provider name',
          hint: 'Shown on the sign-in button',
          value: o.name,
          placeholder: 'Company account',
          set: (v) => set((x) => (x.sso.name = v)),
        },
        {
          kind: 'text',
          type: 'url',
          label: 'Issuer URL',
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
        { kind: 'button', label: 'Redirect URI', hint: back, button: 'Copy', press: copyBack },
      ],
    },
    {
      title: 'Group mapping',
      rows: [
        ...mappingRows(s, set),
        {
          kind: 'pick',
          label: 'Default group',
          hint: 'For new users in none of the groups above. Choose No access if anyone can register with the provider',
          value: o.newcomer,
          options: [...groupOptions(s), ...options({ '': 'No access' })],
          set: (v) => set((x) => (x.sso.newcomer = v)),
        },
        {
          kind: 'text',
          label: 'Groups claim',
          hint: 'Token claim that lists the user’s groups. Nested claims use dots, as in realm.groups',
          value: o.claim,
          placeholder: 'groups',
          set: (v) => set((x) => (x.sso.claim = v.trim())),
        },
        {
          kind: 'text',
          label: 'Additional scopes',
          hint: 'Requested with openid, profile and email',
          value: (o.scopes ?? []).join(' '),
          placeholder: 'groups',
          set: (v) => set((x) => (x.sso.scopes = v.trim() ? v.split(' ') : [])),
        },
      ],
    },
  ];
}
