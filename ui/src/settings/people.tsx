// Who may come in, and what each access group may do.

import type { AccessGroup, May, Person, Settings } from '../api/types';
import { hello } from '../lib/live';
import { newID } from '../lib/settings';
import { plural } from '../lib/time';
import { options } from '../parts/controls';
import { savedSettings } from './fields';
import type { List, Status } from './lists';
import { Cards, type Row } from './rows';

const LEVELS: { value: May; title: string; text: string }[] = [
  { value: 'look', title: 'Only look', text: 'The dashboard, every app and its history. Nothing can be pressed.' },
  { value: 'act', title: 'Look and act', text: 'Also restart, stop, pause and update apps.' },
  { value: 'everything', title: 'Everything', text: 'Also change the settings, and say who may come in.' },
];

const signOn = (s: Settings) => s.signIn.sso.name || 'single sign-on';
const groupsOf = (s: Settings) => s.signIn.groups ?? [];
export const groupOptions = (s: Settings) => groupsOf(s).map((g) => ({ value: g.id, label: g.name || 'No name yet' }));
const nameOfGroup = (s: Settings, id: string) => groupsOf(s).find((g) => g.id === id)?.name ?? 'No group';

const status = (p: Person): Status =>
  p.off
    ? { text: 'Turned off', tone: 'quiet' }
    : p.id === hello.value?.me?.id
      ? { text: 'You', tone: 'good' }
      : { text: 'May come in', tone: 'good' };

const hasPassword = (id: string) => !!savedSettings().signIn.people?.find((p) => p.id === id)?.password;
const waysIn = (p: Person, s: Settings) => [p.password && 'A password', p.issuer && signOn(s)].filter(Boolean).join(' and ');

export const people: List<Person> = {
  add: 'Add someone',
  empty: 'Nobody yet.',
  heads: ['Access group', 'Signs in with'],
  remove: 'Remove this person',
  removeText: (p) =>
    p.issuer
      ? 'They are signed out at once. If your sign-in server still lets them through they come back as someone new, so turn them off instead to keep them out.'
      : 'They are signed out at once, and can’t sign in any more.',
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
              hint: isNew ? 'At least 8 characters. They can change it themselves' : 'A new one signs them out',
              value: p.password,
              set: (v) => set((x) => (x.password = v)),
            },
          ];
    const group: Row = p.linked
      ? {
          kind: 'button',
          label: 'Access group',
          hint: `${signOn(s)} decides this, through the groups that are linked`,
          button: nameOfGroup(s, p.group),
          press: () => undefined,
          disabled: true,
        }
      : {
          kind: 'pick',
          label: 'Access group',
          hint: 'What they may do',
          value: p.group,
          options: groupOptions(s),
          set: (v) => set((x) => (x.group = v)),
        };
    return [{ rows: [...own, group, { kind: 'switch', label: 'May come in', value: !p.off, set: (v) => set((x) => (x.off = !v)) }] }];
  },
};

export const access: List<AccessGroup> = {
  add: 'Add an access group',
  heads: ['May', 'Linked to'],
  remove: 'Remove this group',
  removeText: () => 'Give the people in it another group first.',
  of: groupsOf,
  put: (s, l) => (s.signIn.groups = l),
  fresh: () => ({ id: newID(), name: '', may: 'look', from: [] }),
  card: (g, s) => ({
    id: g.id,
    title: g.name,
    cells: [LEVELS.find((l) => l.value === g.may)?.title ?? g.may, g.from?.join(', ') || 'Nothing'],
    status: {
      text: plural((s.signIn.people ?? []).filter((p) => p.group === g.id).length, 'person').replace('persons', 'people'),
      tone: 'quiet',
    },
  }),
  form: (g, set, s) => [
    {
      rows: [
        { kind: 'text', label: 'Name', value: g.name, placeholder: 'For example Family', set: (v) => set((x) => (x.name = v)) },
        {
          kind: 'wide',
          label: 'What may they do?',
          body: () => <Cards label="What may they do?" value={g.may} options={LEVELS} pick={(v) => set((x) => (x.may = v as May))} />,
        },
        {
          kind: 'long',
          label: 'Groups on your sign-in server',
          hint: `One on each line. Whoever is in one of them there gets this group when they come in with ${signOn(s)}. With several, the one that may do the most counts`,
          value: (g.from ?? []).join('\n'),
          placeholder: 'homelab-admins',
          set: (v) => set((x) => (x.from = v.trim() ? v.split('\n') : [])),
        },
      ],
    },
  ],
};

/** Which group someone new gets, or that they stay out. */
export const newcomerRow = (s: Settings, set: (v: string) => void): Row => ({
  kind: 'pick',
  label: 'Someone new, in no linked group',
  hint: 'Choose “Stays out” when strangers can make an account on that server, as with Google',
  value: s.signIn.sso.newcomer,
  options: [...groupOptions(s).map((o) => ({ ...o, label: `Gets ${o.label}` })), ...options({ '': 'Stays out' })],
  set,
});
