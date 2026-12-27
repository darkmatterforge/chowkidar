// The wide timeline: a lane for each host, and a line to drag to any moment.

import type { JSX } from 'preact';
import { activity, apps, clock, hostName, lost } from '../lib/live';
import { phone } from '../lib/screen';
import { plural } from '../lib/time';
import { lane, stops, tickEvery } from '../lib/uptime';
import { isHost, isUnwatched, OUTSIDE } from '../lib/words';
import { Left, Right } from '../parts/icons';
import { back, flagged, hosts, hurt, lookBack, opened, pickedHosts, slot, slots, slotWords, stretches, tokens } from './state';

const ALL = '';

function lanes() {
  const picked = pickedHosts.value;
  return [ALL, ...hosts.value].map((id) => {
    const mine = apps.value.filter((a) => !id || a.host === id),
      name = id ? (phone.value && id === OUTSIDE ? 'External' : hostName(id)) : 'All hosts';
    const on = id ? picked.includes(hostName(id)) : !picked.length,
      red = mine.filter(hurt).length,
      orange = mine.filter(flagged).length - red;
    const away = !!id && lost.value[id] && !back.value;
    const note = away
      ? 'Unreachable'
      : red
        ? `${red} ${back.value ? 'went down' : 'failing'}`
        : orange
          ? plural(orange, 'warning')
          : !back.value && mine.filter((a) => !isHost(a)).every(isUnwatched)
            ? 'Not checked'
            : 'Healthy';
    const updates = activity.value
      .filter((h) => h.sort === 'update' && (!id || h.host === id))
      .map((h) => Math.floor((h.at - slots.value.from(0)) / slots.value.width));
    return {
      id,
      name,
      on,
      note,
      tone: away || red ? 'bad' : orange ? 'warn' : 'quiet',
      count: mine.filter((a) => !isHost(a)).length,
      dim: picked.length > 0 && !on,
      bars: lane(mine.map(stretches), slots.value),
      updates: [...new Set(updates)].filter((i) => i >= 0 && i < slots.value.count),
    };
  });
}

function pickHost(id: string, on: boolean): void {
  const rest = tokens.value.filter((t) => t.facet !== 'Host'),
    only = on && pickedHosts.value.length === 1;
  tokens.value = !id || only ? rest : [...rest, { facet: 'Host', value: hostName(id) }];
  opened.value = {};
}

/** The moments under the timeline: whole hours or days, placed where they fall. */
function ticks(): { x: string; text: string }[] {
  const s = slots.value,
    start = s.from(0),
    every = tickEvery(s.period) * (phone.value ? 2 : 1),
    c = clock.value;
  const out: { x: string; text: string }[] = [],
    edge = s.period.length * (phone.value ? 0.16 : 0.06);
  // step by hours to the first round moment in the person's own time zone
  let at = Math.ceil(start / 3_600_000) * 3_600_000;
  while (c.hour(at) % (s.period.key === '24h' ? 4 : 24) !== 0) at += 3_600_000;
  for (; at < s.now - edge; at += every)
    out.push({
      x: `${(100 * (at - start)) / s.period.length}%`,
      text: s.period.key === '24h' ? c.time(at) : s.period.key === '7d' ? c.weekday(at) : c.date(at),
    });
  return out;
}

export function Timeline(): JSX.Element {
  const list = lanes(),
    n = slots.value.count,
    at = slot.value;
  const picked = list.filter((l) => l.id && l.on),
    trouble = slots.value.each((i) => (picked.length ? picked : [list[0]!]).some((l) => l.bars.trouble[i]));
  const all = stops(trouble),
    cur = at ?? n - 1,
    earlier = all.filter((i) => i < cur).pop(),
    later = back.value ? all.find((i) => i > cur) : undefined;
  const step =
    at !== null && trouble[at]
      ? `Problem ${all.filter((i) => i <= at).length} of ${all.length}`
      : all.length
        ? plural(all.length, 'problem')
        : 'No problems';
  const place = at === null ? 100 : (100 * (at + 0.5)) / n;
  return (
    <section class="timeline" aria-label="Timeline of every host">
      <div class="time-row head">
        <div class="names">
          <div role="group" aria-label="Step through problems" class="stepper">
            <button
              type="button"
              aria-label="Earlier problem"
              title="Earlier problem"
              disabled={earlier === undefined}
              onClick={() => lookBack(earlier!)}
            >
              <Left />
            </button>
            <span class="desk" aria-live="polite">
              {step}
            </span>
            <button
              type="button"
              aria-label="Later problem"
              title="Later problem"
              disabled={later === undefined}
              onClick={() => lookBack(later!)}
            >
              <Right />
            </button>
          </div>
        </div>
        <div class="flag-row">
          {!back.value && <span class="mute">{phone.value ? `${step}, drag to view` : 'Drag along the timeline to view past status'}</span>}
          <span class="flag" style={{ left: `${place}%`, transform: `translateX(-${place}%)` }}>
            {slotWords.value}
          </span>
        </div>
      </div>
      <div class="time-row">
        <div class="names">
          {list.map((l) => (
            <button key={l.id} type="button" class="lane" aria-pressed={l.on} onClick={() => pickHost(l.id, l.on)}>
              <span class="name">{l.name}</span>
              <span class="mute">{l.count}</span>
              <span class={`note ${l.tone}`}>{l.note}</span>
            </button>
          ))}
        </div>
        <div class="bars">
          {list.map((l) => (
            <svg key={l.id} viewBox={`0 0 ${n} 100`} preserveAspectRatio="none" aria-hidden="true" class={l.dim ? 'dim' : ''}>
              <path d={l.bars.ok} fill="var(--ok)" />
              <path d={l.bars.none} fill="var(--none)" />
              <path d={l.bars.down} fill="var(--down)" />
              <path d={l.updates.map((i) => `M${i + 0.5} 0l.5 26h-1z`).join('')} fill="var(--up)" />
            </svg>
          ))}
          <Cursor />
          <Scrubber label="Look back in time" />
        </div>
      </div>
      <div class="time-row">
        <div class="names" />
        <div class="ticks">
          {ticks().map((t) => (
            <span key={t.x} style={{ left: t.x }}>
              {t.text}
            </span>
          ))}
        </div>
      </div>
      <div class="legend">
        <span>
          <i class="ok" />
          Healthy
        </span>
        <span>
          <i class="down" />
          Failing, height shows how many
        </span>
        <span>
          <i class="none" />
          Not monitored or paused
        </span>
        <span>
          <svg width="10" height="9" viewBox="0 0 10 9" aria-hidden="true">
            <path d="M5 0l5 9H0z" fill="var(--up)" />
          </svg>
          Update installed
        </span>
      </div>
    </section>
  );
}

/** Where on the bars the page is looking. */
export function Cursor(p: { frame?: boolean }): JSX.Element | null {
  const at = slot.value,
    n = slots.value.count;
  if (p.frame && at === null) return null;
  const style = at === null ? { left: 'calc(100% - 2px)', width: '2px' } : { left: `${(100 * at) / n}%`, width: `${100 / n}%` };
  return <span aria-hidden="true" class={p.frame ? 'cursor frame' : at === null ? 'cursor' : 'cursor then'} style={style} />;
}

/** An unseen slider over the bars, so dragging, touch and the arrow keys all work. */
export function Scrubber(p: { label: string }): JSX.Element {
  const at = slot.value,
    n = slots.value.count;
  return (
    <input
      class="scrubber"
      type="range"
      min="0"
      max={n}
      step="0.1"
      value={at === null ? n : at + 0.5}
      aria-label={p.label}
      aria-valuetext={slotWords.value}
      onInput={(e) => lookBack(Math.floor(Number(e.currentTarget.value)))}
      onKeyDown={(e) => {
        const by = { ArrowLeft: -1, ArrowDown: -1, ArrowRight: 1, ArrowUp: 1 }[e.key];
        if (!by) return;
        e.preventDefault();
        lookBack((at ?? n - 1) + by);
      }}
    />
  );
}
