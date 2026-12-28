// The users, their roles, and how single sign-on gives people those.

import type { May, Person, Settings } from '../api/types';
import { hello } from '../lib/live';
import { newID } from '../lib/settings';
import { options } from '../parts/controls';
import { PLACE_SECRET, savedSettings } from './fields';
import type { List, Status } from './lists';
import { type Block, Cards, type Row } from './rows';

const ROLES: { value: May; title: string; text: string }[] = [
  { value: 'everything', title: 'Admin', text: 'Full access, including settings and users.' },
  { value: 'act', title: 'Operator', text: 'View, and restart, stop, pause and update apps.' },
  { value: 'look', title: 'Read only', text: 'View the dashboard, every app and its history.' },
];
const roleName = (may: May) => ROLES.find((r) => r.value === may)?.title ?? may;

const signOn = (s: Settings) => s.signIn.sso.name || 'Single sign-on';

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
  heads: ['Role', 'Sign-in method'],
  remove: 'Delete user',
  removeText: (p) =>
    p.issuer
      ? 'The user is signed out immediately. If your identity provider still allows them, the account is created again at their next sign-in. Disable the user instead to block access.'
      : 'The user is signed out immediately and can no longer sign in.',
  of: (s) => s.signIn.people ?? [],
  put: (s, l) => (s.signIn.people = l),
  fresh: () => ({
    id: newID(),
    name: '',
    may: 'look',
    off: false,
    made: new Date().toISOString(),
    password: '',
    issuer: '',
    linked: false,
  }),
  card: (p, s) => ({ id: p.id, title: p.name, cells: [roleName(p.may), waysIn(p, s)], status: status(p) }),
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
    const role: Row = p.linked
      ? {
          kind: 'button',
          label: 'Role',
          hint: `Managed by ${signOn(s)}, through the role mapping`,
          button: roleName(p.may),
          press: () => undefined,
          disabled: true,
        }
      : {
          kind: 'wide',
          label: 'Role',
          body: () => <Cards label="Role" value={p.may} options={ROLES} pick={(v) => set((x) => (x.may = v as May))} />,
        };
    return [{ rows: [...own, role, { kind: 'switch', label: 'Active', value: !p.off, set: (v) => set((x) => (x.off = !v)) }] }];
  },
};

/** One line for each role: which groups of the identity provider give it. */
const mappingRows = (s: Settings, set: Change): Row[] =>
  ROLES.map((r) => ({
    kind: 'text',
    label: `${r.title} groups`,
    hint: r.text,
    value: (s.signIn.sso.roles?.[r.value] ?? []).join(','),
    placeholder: 'Comma-separated',
    set: (v) => set((x) => (x.sso.roles = { ...x.sso.roles, [r.value]: v.trim() ? v.split(',') : [] })),
  }));

type Change = (f: (x: Settings['signIn']) => void) => void;

/** Any OpenID Connect provider: where it is, and which of its groups give which role. */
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
      title: 'Role mapping',
      rows: [
        ...mappingRows(s, set),
        {
          kind: 'pick',
          label: 'Default role',
          hint: 'For new users in none of the groups above. Choose No access if anyone can register with the provider',
          value: o.newcomer,
          options: [...ROLES.map((r) => ({ value: r.value, label: r.title })), ...options({ '': 'No access' })],
          set: (v) => set((x) => (x.sso.newcomer = v as May | '')),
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
