// Everything that happened, across all apps.

import type { JSX } from 'preact';
import { signal } from '@preact/signals';
import { activity, clock, hostName, now } from '../lib/live';
import type { Happening } from '../lib/activity';
import { back, openApp, pickedHosts, slot, slots, slotWords } from './state';

const FIRST = 9;
const STEP = 10;

const KINDS: Record<string, (h: Happening) => boolean> = {
  All: () => true,
  'Still going': (h) => h.end === null,
  Problems: (h) => h.sort === 'problem',
  Updates: (h) => h.sort === 'update',
};
const kind = signal('All');
const count = signal(FIRST);

/** Whether something was going on in the bar that is looked at. */
export function inSlot(h: Happening): boolean {
  const i = slot.value;
  return i !== null && h.at < slots.value.to(i) && (h.end ?? Infinity) >= slots.value.from(i);
}

export const markOf = (h: Happening) => (h.sort === 'update' ? 'dot up' : h.sort === 'note' ? 'dot none' : 'dot square down');

export function Feed(): JSX.Element {
  const picked = pickedHosts.value, base = activity.value.filter((h) => (!picked.length || picked.includes(hostName(h.host))) && (!back.value || inSlot(h)));
  const hits = base.filter(KINDS[kind.value]!), days = new Map<string, Happening[]>();
  for (const h of hits.slice(0, count.value)) {
    const day = clock.value.day(h.at, now.value);
    days.set(day, [...(days.get(day) ?? []), h]);
  }
  return (
    <div class="feed">
      <h2>Everything that happened</h2>
      <p class="mute">{back.value ? `During ${slotWords.value}` : `${picked.join(' and ') || 'Every app'}, last 90 days. Pick an app to see only its own.`}</p>
      <div role="group" aria-label="Kind of activity" class="pills">
        {Object.keys(KINDS).map((k) => (
          <button
            key={k}
            type="button"
            aria-pressed={k === kind.value}
            class={k === 'Still going' ? 'bad' : ''}
            onClick={() => {
              kind.value = k;
              count.value = FIRST;
            }}
          >
            {k} {base.filter(KINDS[k]!).length}
          </button>
        ))}
      </div>
      {!hits.length && <p class="mute gap">Nothing happened here. {back.value ? 'Try another moment, or show all.' : ''}</p>}
      {[...days].map(([day, list]) => (
        <div key={day} class="day">
          <h3>{day}</h3>
          {list.map((h) => (
            <button key={h.id} type="button" disabled={!h.app} onClick={() => openApp({ host: h.host, name: h.app }, 'Overview')}>
              <span class="mute time">{clock.value.time(h.at)}</span>
              <span class={markOf(h)} aria-hidden="true" />
              <span class="grow">
                <strong>{h.app || hostName(h.host)}</strong> {h.title}
                <span class={h.end === null ? 'say bad' : 'say'}>{h.text}</span>
              </span>
            </button>
          ))}
        </div>
      ))}
      {hits.length > count.value && (
        <button type="button" class="button" onClick={() => (count.value += STEP)}>
          Show {Math.min(STEP, hits.length - count.value)} older
        </button>
      )}
    </div>
  );
}
