// The apps, in groups, as cards, a table or tiles.

import type { JSX } from 'preact';
import { signal } from '@preact/signals';
import { api } from '../api/client';
import type { App } from '../api/types';
import { activity, checkNames, hostName, look, lookSoon } from '../lib/live';
import { brief, plural } from '../lib/time';
import { percentUp, sayPercent, strip, together } from '../lib/uptime';
import { isBad, isHost, isUnwatched, kindOf, nameOf, OUTSIDE, shortImage, stateWord, toneOf } from '../lib/words';
import { attempt, Select, Strip } from '../parts/controls';
import { Turn } from '../parts/icons';
import { saved } from '../lib/settings';
import { group } from './pick';
import { Filters, GROUPS, Search } from './search';
import { activeState, back, by, clearFilters, downThen, flagged, groupBy, hosts, hurt, narrowed, openApp, opened, period, picked, scoped, shown, slots, stretches, tokens, words } from './state';
import { apps } from '../lib/live';
import { Cursor } from './timeline';

/** Groups whose healthy apps are shown although others in it need attention. */
const rest = signal<Record<string, boolean>>({});

const groupName = (a: App) => (by.value === 'host' ? hostName(a.host) : by.value === 'type' ? kindOf(a).many : a.group || kindOf(a).many);
const weight = (a: App) => (hurt(a) ? 10 : flagged(a) ? 1 : 0);

export function List(): JSX.Element {
  const groups = group(shown.value, groupName, by.value === 'host' ? hosts.value.map(hostName) : (saved.value?.settings.groups.order ?? []), weight);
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
      {groups.map((g) => (
        <Group key={g.name} name={g.name} apps={g.apps} />
      ))}
    </section>
  );
}

function groupNote(list: App[]): { text: string; tone: string } {
  const red = list.filter(hurt).length, orange = list.filter(flagged).length - red, updates = back.value ? 0 : list.filter((a) => a.update?.new).length, idle = list.filter(isUnwatched).length;
  if (red) return { text: `${red} ${back.value ? 'went down' : 'failing'}`, tone: 'bad' };
  if (orange) return { text: plural(orange, 'warning'), tone: 'warn' };
  if (updates) return { text: plural(updates, 'update'), tone: 'up' };
  if (back.value) return { text: `${list.length} fine`, tone: 'quiet' };
  if (list.length === 1) return { text: stateWord(list[0]!), tone: 'quiet' };
  return { text: idle === list.length ? 'Not checked' : `${list.length - idle} healthy`, tone: 'quiet' };
}

function Group(p: { name: string; apps: App[] }): JSX.Element {
  const graph = look.value.graph, red = p.apps.some(hurt), note = groupNote(p.apps);
  const open = opened.value[p.name] ?? (red || narrowed.value || graph === 'grid' || look.value.openHealthy);
  // in a group with trouble, the healthy ones step back
  const busy = p.apps.filter((a) => flagged(a) || (!back.value && (!!a.update?.new || isUnwatched(a))) || isPicked(a));
  const hide = open && red && !narrowed.value && graph !== 'grid' && !look.value.openHealthy && busy.length < p.apps.length;
  const list = hide && !rest.value[p.name] ? busy : p.apps;
  const bars = together(p.apps.map(stretches), slots.value);
  return (
    <div class="group">
      <button type="button" class="group-head" aria-expanded={open} onClick={() => (opened.value = { ...opened.value, [p.name]: !open })}>
        <Turn />
        <span class="name">{p.name}</span>
        {open ? <span class="grow" /> : <Strip bars={bars} slots={slots.value.count} height={12} class="grow" />}
        <span class={`note ${note.tone}`}>{note.text}</span>
      </button>
      {open && (
        <div class={graph}>
          {list.map((a) => (graph === 'cards' ? <Card key={a.host + a.name} app={a} /> : graph === 'table' ? <Row key={a.host + a.name} app={a} /> : <Tile key={a.host + a.name} app={a} />))}
        </div>
      )}
      {hide && (
        <button type="button" class="rest" onClick={() => (rest.value = { ...rest.value, [p.name]: !rest.value[p.name] })}>
          {rest.value[p.name] ? 'Hide the healthy ones' : `Show ${p.apps.length - busy.length} more, all healthy`}
        </button>
      )}
    </div>
  );
}

const isPicked = (a: App) => picked.value?.host === a.host && picked.value?.name === a.name;

/** What one app looks like in the list, now or at the moment that is looked at. */
function view(a: App) {
  const list = stretches(a), start = slots.value.from(0), up = sayPercent(percentUp(list, start, slots.value.now)), down = downThen(a);
  const word = !back.value ? (a.state === 'paused' && !a.alone && a.check ? pausedWith(a) : stateWord(a)) : down ? `Down for ${brief(down)}` : 'Fine';
  const count = activity.value.filter((h) => h.sort === 'problem' && h.host === a.host && h.app === a.name && h.at >= start).length;
  return { on: isPicked(a), up, word, tone: back.value ? (down ? 'bad' : 'quiet') : toneOf(a), bars: strip(list, slots.value), alt: `${up} uptime, ${plural(count, 'problem')} in ${period.value.words}`, open: () => openApp(a) };
}

export const pausedWith = (a: App) => (a.held.includes('maintenance') ? 'In maintenance' : `Paused with ${checkNames.value[a.check] ?? 'its check'}`);

function Card({ app }: { app: App }): JSX.Element {
  const v = view(app), place = isHost(app) ? app.address || kindOf(app).one : app.kind ? (by.value === 'type' ? '' : kindOf(app).one) : by.value !== 'host' && hosts.value.filter((h) => h !== OUTSIDE).length > 1 ? `on ${hostName(app.host)}` : '';
  return (
    <div class={v.on ? 'card on' : 'card'}>
      <button type="button" aria-pressed={v.on} onClick={v.open}>
        <span class="line">
          <strong>{nameOf(app)}</strong>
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

function Row({ app }: { app: App }): JSX.Element {
  const v = view(app);
  return (
    <button type="button" class={v.on ? 'on' : ''} aria-pressed={v.on} onClick={v.open}>
      <strong>{nameOf(app)}</strong>
      <span class={`note ${v.tone}`}>{v.word}</span>
      <span class="mute cut">{app.kind ? app.address : shortImage(app.image)}</span>
      <Strip bars={v.bars} slots={slots.value.count} height={15} />
      <strong class="end">{v.up}</strong>
    </button>
  );
}

function Tile({ app }: { app: App }): JSX.Element {
  const v = view(app);
  return (
    <button type="button" class={`${v.on ? 'on' : ''} ${v.tone}`} aria-pressed={v.on} onClick={v.open}>
      <strong>{nameOf(app)}</strong>
      <span class={`note ${v.tone}`}>{v.word}</span>
      <span class="big">{v.up}</span>
      <Strip bars={v.bars} slots={slots.value.count} height={12} />
    </button>
  );
}

/** What an update is called: its version, or only "Update" when the tag stays the same. */
export function updateWord(a: App): string {
  const u = a.update!, to = shortImage(u.new);
  return to === shortImage(u.image) ? 'Update' : `Update to ${to}`;
}

export const install = (a: App, image: string) => attempt(() => api.update(a.host, a.name, image), `${a.name} is next in line for ${shortImage(image)}.`).then(lookSoon);

function UpdateButton({ app }: { app: App }): JSX.Element | null {
  const u = app.update;
  if (app.doing || u?.approved) return <span class="busy">{app.doing ? 'Updating…' : 'Waiting its turn'}</span>;
  if (u?.keeper || u?.fixed) return null; // its page says who updates it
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

/** Over the list of updates: install every small one, one after another. */
function UpdateAll(): JSX.Element | null {
  const mine = scoped.value.filter((a) => !a.update?.keeper && !a.update?.fixed);
  const small = mine.filter((a) => a.update?.new && !a.update.approved && !a.doing), big = mine.filter((a) => a.update?.bigger);
  if (!small.length && !big.length) return null;
  const names = big.map((a) => `${a.name} ${shortImage(a.update!.bigger)}`).join(' and ');
  return (
    <div class="bar blue">
      <div class="grow">
        <strong>{small.length ? `${plural(small.length, 'small update')} can go together` : 'Only big versions left'}</strong>
        <p>
          {big.length > 0 && `${names} ${big.length > 1 ? 'are big versions, so they wait' : 'is a big version, so it waits'} for you. `}
          One at a time, and any that fails goes back by itself.
        </p>
      </div>
      {small.length > 0 && (
        <button type="button" class="button main" onClick={() => attempt(async () => { for (const a of small) await api.update(a.host, a.name, a.update!.new); }, `${plural(small.length, 'app')} in line.`).then(lookSoon)}>
          Update all {small.length}
        </button>
      )}
    </div>
  );
}
