// The apps, in groups, as cards, a table or tiles.

import { signal } from '@preact/signals';
import type { JSX } from 'preact';
import { api } from '../api/client';
import type { App } from '../api/types';
import { activity, apps, canAct, canChange, checkNames, hostName, look, lookSoon, watchOnly } from '../lib/live';
import { link } from '../lib/router';
import { saved } from '../lib/settings';
import { brief, plural } from '../lib/time';
import { type Bars, percentUp, sayPercent, strip, together } from '../lib/uptime';
import { isBad, isHost, isUnwatched, kindOf, nameIn, OUTSIDE, shortImage, shortIn, stateWord, toneOf } from '../lib/words';
import { attempt, confirm, Select, Strip } from '../parts/controls';
import { Turn } from '../parts/icons';
import { group } from './pick';
import { Filters, GROUPS, Search } from './search';
import {
  activeState,
  back,
  by,
  clearFilters,
  downThen,
  flagged,
  groupBy,
  hosts,
  hurt,
  narrowed,
  openApp,
  opened,
  period,
  picked,
  scoped,
  shown,
  slots,
  stretches,
  tokens,
  words,
} from './state';
import { Cursor } from './timeline';

/** Groups whose healthy apps are shown although others in it need attention. */
const rest = signal<Record<string, boolean>>({});

const groupName = (a: App) => (by.value === 'host' ? hostName(a.host) : by.value === 'type' ? kindOf(a).many : a.group || kindOf(a).many);
/** With more apps than this, groups where all is well start closed, or the page never ends. */
const MANY = 40;
const many = () => apps.value.length > MANY;

const weight = (a: App) => (hurt(a) ? 10 : flagged(a) ? 1 : 0);

export function List(): JSX.Element {
  const groups = group(
    shown.value,
    groupName,
    by.value === 'host' ? hosts.value.map(hostName) : (saved.value?.settings.groups.order ?? []),
    weight,
  );
  const closed = groups.some((g) => !isOpen(g.name, g.apps));
  return (
    <section class="list" aria-label="Apps">
      <div class="desk row">
        <h2>Apps</h2>
        <label class="inline">
          Group by
          <Select value={by.value} options={GROUPS} pick={(v) => (groupBy.value = v)} />
        </label>
      </div>
      <Search />
      <Filters />
      {narrowed.value && (
        <div role="status" class="result row">
          <span>
            Showing {shown.value.length} of {apps.value.length}
            {activeState.value !== 'All' && `, ${activeState.value.toLowerCase()}`}
          </span>
          <button type="button" class="text-button" onClick={clearFilters}>
            Clear all
          </button>
        </div>
      )}
      {activeState.value === 'Updates' && !back.value && <UpdateAll />}
      {activeState.value === 'Not checked' && !back.value && <CheckAll />}
      {!groups.length && (
        <div class="nothing">
          <p class="mute">
            No app matches{words.value.trim() && ` “${words.value.trim()}”`}
            {tokens.value.length > 0 && ` with ${tokens.value.map((t) => t.value).join(' and ')}`}
            {activeState.value !== 'All' && ` under ${activeState.value}`}.
          </p>
          <button type="button" class="button" onClick={clearFilters}>
            Clear search and filters
          </button>
        </div>
      )}
      {groups.length > 1 && (
        <button
          type="button"
          class="text-button all"
          onClick={() => (opened.value = Object.fromEntries(groups.map((g) => [g.name, closed])))}
        >
          {closed ? 'Open all groups' : 'Close all groups'}
        </button>
      )}
      <div class={`groups as-${look.value.graph}`}>
        {groups.map((g) => (
          <Group key={g.name} name={g.name} apps={g.apps} />
        ))}
      </div>
    </section>
  );
}

function groupNote(list: App[]): { text: string; tone: string } {
  const red = list.filter(hurt).length,
    orange = list.filter(flagged).length - red,
    updates = back.value ? 0 : list.filter((a) => a.update?.new).length,
    idle = list.filter(isUnwatched).length;
  if (red) return { text: `${red} ${back.value ? 'went down' : 'failing'}`, tone: 'bad' };
  if (orange) return { text: plural(orange, 'warning'), tone: 'warn' };
  if (updates) return { text: plural(updates, 'update'), tone: 'up' };
  if (back.value) return { text: `${list.length} healthy`, tone: 'quiet' };
  if (list.length === 1) return { text: stateWord(list[0]!), tone: 'quiet' };
  return { text: idle === list.length ? 'Not checked' : `${list.length - idle} healthy`, tone: 'quiet' };
}

function isOpen(name: string, list: App[]): boolean {
  const l = look.value;
  return opened.value[name] ?? (list.some(hurt) || narrowed.value || l.openHealthy || (l.graph === 'grid' && !many()));
}

function Group(p: { name: string; apps: App[] }): JSX.Element {
  const graph = look.value.graph,
    red = p.apps.some(hurt),
    note = groupNote(p.apps);
  const open = isOpen(p.name, p.apps);
  // in a group with trouble, the healthy ones step back
  const busy = p.apps.filter(
    (a) => flagged(a) || (!back.value && (!!a.update?.new || a.state === 'paused' || a.state === 'stopped')) || isPicked(a),
  );
  const hide = open && red && !narrowed.value && (graph !== 'grid' || many()) && !look.value.openHealthy && busy.length < p.apps.length;
  const list = hide && !rest.value[p.name] ? busy : p.apps;
  const bars = together(p.apps.map(stretches), slots.value),
    show = () => (opened.value = { ...opened.value, [p.name]: !open });
  if (!open && graph === 'grid')
    return p.apps.length === 1 ? (
      <Tile app={p.apps[0]!} group={p.name} />
    ) : (
      <GroupTile name={p.name} count={p.apps.length} note={note} bars={bars} open={show} />
    );
  return (
    <div class={open ? 'group open' : 'group'}>
      <button type="button" class="group-head" aria-expanded={open} onClick={show}>
        <Turn />
        <span class="name">{p.name}</span>
        {!open && <Strip bars={bars} slots={slots.value.count} height={graph === 'cards' ? 24 : 12} class="grow" />}
        <span class={`note ${note.tone}`}>{note.text}</span>
      </button>
      {open && (
        <div class={graph}>
          {list.map((a) =>
            graph === 'cards' ? (
              <Card key={a.host + a.name} app={a} group={p.name} />
            ) : graph === 'table' ? (
              <Row key={a.host + a.name} app={a} group={p.name} />
            ) : (
              <Tile key={a.host + a.name} app={a} group={p.name} />
            ),
          )}
        </div>
      )}
      {hide && (
        <button type="button" class="rest" onClick={() => (rest.value = { ...rest.value, [p.name]: !rest.value[p.name] })}>
          {rest.value[p.name] ? 'Show fewer' : `Show ${p.apps.length - busy.length} more`}
        </button>
      )}
    </div>
  );
}

const isPicked = (a: App) => picked.value?.host === a.host && picked.value?.name === a.name;

/** What one app looks like in the list, now or at the moment that is looked at. */
function view(a: App) {
  const list = stretches(a),
    start = slots.value.from(0),
    up = sayPercent(percentUp(list, start, slots.value.now)),
    down = downThen(a);
  const word = !back.value
    ? a.state === 'paused' && !a.alone && a.check
      ? pausedWith(a)
      : stateWord(a)
    : down
      ? `Down for ${brief(down)}`
      : 'Healthy';
  const count = activity.value.filter((h) => h.sort === 'problem' && h.host === a.host && h.app === a.name && h.at >= start).length;
  return {
    on: isPicked(a),
    up,
    word,
    tone: back.value ? (down ? 'bad' : 'quiet') : toneOf(a),
    bars: strip(list, slots.value),
    alt: `${up} uptime, ${plural(count, 'problem')} in ${period.value.words}`,
    open: () => openApp(a),
  };
}

const pausedWith = (a: App) =>
  a.held.includes('maintenance') ? 'In maintenance' : `Paused with ${checkNames.value[a.check] ?? 'its check'}`;

/** An app's name in its group. */
const called = (a: App, group: string) => nameIn({ ...a, name: shortIn(a.name, group) });

type Shown = { app: App; group: string };

function Card({ app, group }: Shown): JSX.Element {
  const v = view(app),
    place = isHost(app)
      ? app.address || kindOf(app).one
      : app.kind
        ? by.value === 'type'
          ? ''
          : kindOf(app).one
        : by.value !== 'host' && hosts.value.filter((h) => h !== OUTSIDE).length > 1
          ? `on ${hostName(app.host)}`
          : '';
  return (
    <div class={v.on ? 'card on' : 'card'}>
      <button type="button" aria-pressed={v.on} onClick={v.open}>
        <span class="line">
          <strong>{called(app, group)}</strong>
          <span class={`note ${v.tone}`}>{v.word}</span>
          <span class="mute">{place}</span>
          <span class="grow" />
          <strong>{v.up}</strong>
        </span>
        <span class="over">
          <Strip bars={v.bars} slots={slots.value.count} height={24} label={v.alt} />
          <Cursor frame />
        </span>
      </button>
      {!back.value && <UpdateButton app={app} />}
    </div>
  );
}

function Row({ app, group }: Shown): JSX.Element {
  const v = view(app);
  return (
    <button type="button" class={v.on ? 'on' : ''} aria-pressed={v.on} onClick={v.open}>
      <strong>{called(app, group)}</strong>
      <span class={`note ${v.tone}`}>{v.word}</span>
      <span class="mute cut">{app.kind ? app.address : shortImage(app.image)}</span>
      <Strip bars={v.bars} slots={slots.value.count} height={15} />
      <strong class="end">{v.up}</strong>
    </button>
  );
}

function Tile({ app, group }: Shown): JSX.Element {
  const v = view(app);
  return (
    <button type="button" class={`tile ${v.on ? 'on' : ''} ${v.tone}`} aria-pressed={v.on} onClick={v.open}>
      <strong>{called(app, group)}</strong>
      <span class="foot">
        <span class={`note ${v.tone}`}>{v.word}</span>
        <span class="big">{v.up}</span>
      </span>
      <Strip bars={v.bars} slots={slots.value.count} height={8} />
    </button>
  );
}

/** A closed group among the tiles. */
function GroupTile(p: { name: string; count: number; note: { text: string; tone: string }; bars: Bars; open: () => void }): JSX.Element {
  return (
    <button type="button" class="tile" aria-expanded={false} onClick={p.open}>
      <strong>
        <Turn />
        {p.name}
      </strong>
      <span class="foot">
        <span class={`note ${p.note.tone}`}>{p.note.text}</span>
        <span class="mute">{plural(p.count, 'app')}</span>
      </span>
      <Strip bars={p.bars} slots={slots.value.count} height={8} />
    </button>
  );
}

/** What an update is called: its version, or only "Update" when the tag stays the same. */
export function updateWord(a: App): string {
  const u = a.update!,
    to = shortImage(u.new);
  return to === shortImage(u.image) ? 'Update' : `Update to ${to}`;
}

/** Installs a version, after asking when that is more than people may expect of one press. */
export async function install(a: App, image: string, sure = false): Promise<void> {
  const why = [
    watchOnly.value && 'Monitor-only mode is on, but updates started manually are still installed.',
    a.update?.database &&
      'This is a database. Apps that use it are interrupted during the update, and rolling back isn’t always possible. Its data is backed up first.',
  ].filter(Boolean);
  if (
    why.length &&
    !sure &&
    !(await confirm({
      title: `Update ${a.name} to ${shortImage(image)}?`,
      text: why.join(' '),
      yes: 'Update',
      red: !!a.update?.database,
    }))
  )
    return;
  await attempt(() => api.update(a.host, a.name, image), `Update of ${a.name} to ${shortImage(image)} queued.`);
  lookSoon();
}

function UpdateButton({ app }: { app: App }): JSX.Element | null {
  const u = app.update;
  if (app.doing || u?.approved) return <span class="busy">{app.doing ? 'Updating…' : 'Queued'}</span>;
  if (u?.keeper || u?.fixed || !canAct.value) return null; // its page says who updates it
  if (u?.new && !isBad(app))
    return (
      <button type="button" class="button blue" onClick={() => install(app, u.new)}>
        {updateWord(app)}
      </button>
    );
  if (u?.bigger)
    return (
      <button type="button" class="button blue" onClick={() => openApp(app, 'Versions')}>
        Review {shortImage(u.bigger)}
      </button>
    );
  return null;
}

/** Over the list of apps without a check: one check for all of them on a host. */
function CheckAll(): JSX.Element | null {
  const count = new Map<string, number>();
  for (const a of scoped.value) if (!a.state && !a.kind) count.set(a.host, (count.get(a.host) ?? 0) + 1);
  if (!count.size || !canChange.value) return null;
  return (
    <div class="bar blue">
      <div class="grow">
        <strong>Apps without a check</strong>
        <p>Their status is shown, but no notifications are sent. One check can cover all of them, including apps added later.</p>
      </div>
      {[...count].map(([host, n]) => (
        <a key={host} class="button" {...link(`/settings/checks/new?rest=${encodeURIComponent(host)}`)}>
          Add check for all {n} on {hostName(host)}
        </a>
      ))}
    </div>
  );
}

/** Over the list of updates: install every small one, one after another. Databases are left for a person to do one by one. */
function UpdateAll(): JSX.Element | null {
  if (watchOnly.value || !canAct.value) return null;
  const mine = scoped.value.filter((a) => !a.update?.keeper && !a.update?.fixed);
  const small = mine.filter((a) => a.update?.new && !a.update.database && !a.update.approved && !a.doing),
    big = mine.filter((a) => a.update?.bigger);
  if (!small.length && !big.length && !mine.some((a) => a.update?.new && a.update.database)) return null;
  const kept = mine.filter((a) => a.update?.new && a.update.database).map((a) => a.name);
  const all = async () => {
    if (
      !(await confirm({
        title: `Update ${plural(small.length, 'app')}?`,
        text: `${small.map((a) => a.name).join(', ')}. Apps are updated and restarted one at a time.`,
        yes: 'Update all',
        red: false,
      }))
    )
      return;
    await attempt(
      async () => {
        for (const a of small) await api.update(a.host, a.name, a.update!.new);
      },
      `${plural(small.length, 'app')} queued for update.`,
    );
    lookSoon();
  };
  const names = big.map((a) => `${a.name} ${shortImage(a.update!.bigger)}`).join(' and ');
  return (
    <div class="bar blue">
      <div class="grow">
        <strong>{small.length ? `${plural(small.length, 'update')} available` : 'Updates that require approval'}</strong>
        <p>
          {big.length > 0 && `${names} ${big.length > 1 ? 'are major updates and require' : 'is a major update and requires'} approval. `}
          {kept.length > 0 && `Databases aren’t included: ${kept.join(', ')}. `}
          Installed one at a time, with automatic rollback on failure.
        </p>
      </div>
      {small.length > 0 && (
        <button type="button" class="button main" onClick={all}>
          Update all {small.length}
        </button>
      )}
    </div>
  );
}
