// Arranging the groups on the dashboard: press apps to pick them, then say where they go.

import type { JSX } from 'preact';
import { useEffect, useRef, useState } from 'preact/hooks';
import { apps, hostName } from '../lib/live';
import { draft, edit } from '../lib/settings';
import { plural } from '../lib/time';
import { keyOf } from '../lib/uptime';
import { isHost, shortIn } from '../lib/words';
import { options } from '../parts/controls';
import { Cross, Grip } from '../parts/icons';
import { usePages } from '../parts/pager';
import { useDrag } from './drag';
import { Blocks } from './rows';

const NONE = 'No group';

export function Groups(): JSX.Element {
  const [picked, setPicked] = useState<string[]>([]),
    [made, setMade] = useState(''),
    [words, setWords] = useState(''),
    list = useRef<HTMLDivElement>(null);
  const g = draft.value!.groups,
    placed = g.placed ?? {};
  const where = (key: string, now: string) => placed[key] ?? now;
  const all = apps.value
    .filter((a) => !isHost(a))
    .map((a) => ({ key: keyOf(a.host, a.name), name: a.name, host: a.host, group: where(keyOf(a.host, a.name), a.group) }));
  const twice = new Set(all.map((a) => a.name).filter((n, i, l) => l.indexOf(n) !== i));
  const order = g.order ?? [],
    names = [
      ...new Set([
        ...order,
        ...all
          .map((a) => a.group)
          .filter(Boolean)
          .sort((a, b) => a.localeCompare(b)),
      ]),
    ];
  const move = (to: string, keys: string[]) =>
    edit((s) => (s.groups.placed = { ...s.groups.placed, ...Object.fromEntries(keys.map((k) => [k, to])) }));
  const rename = (from: string, to: string) => {
    if (!to.trim() || to === from) return;
    move(
      to.trim(),
      all.filter((a) => a.group === from).map((a) => a.key),
    );
    edit((s) => (s.groups.order = names.map((n) => (n === from ? to.trim() : n))));
  };
  const arrange = (next: string[]) => edit((s) => (s.groups.order = next));
  const put = (from: number, to: number) => {
    const next = [...names],
      [x] = next.splice(from, 1);
    next.splice(to, 0, x!);
    arrange(next);
  };
  const find = words.trim().toLowerCase(),
    hit = (text: string) => text.toLowerCase().includes(find);
  const matching = find ? names.filter((n) => hit(n) || all.some((a) => a.group === n && hit(a.name))) : names;
  const { list: page, from, show, pager } = usePages(matching, 'groups');
  const drag = useDrag((a, b) => put(from + a, from + b));
  // an arrow at the edge of a page takes the group along to the next one
  const shift = (i: number, by: number) => {
    put(i, i + by);
    if (!find) show(i + by);
  };
  const add = () => {
    let name = 'New group';
    for (let i = 2; names.includes(name); i++) name = `New group ${i}`;
    arrange([name, ...names]);
    setMade(name);
    setWords('');
    show(0);
  };
  useEffect(() => {
    if (made) list.current?.querySelector('input')?.select(); // ready to be named
  }, [made]);
  const chips = (list: typeof all) =>
    list.map((a) => {
      const on = picked.includes(a.key);
      return (
        <button
          key={a.key}
          type="button"
          aria-pressed={on}
          onClick={() => setPicked(on ? picked.filter((k) => k !== a.key) : [...picked, a.key])}
        >
          {shortIn(a.name, a.group)}
          {twice.has(a.name) && <span class="mute"> on {hostName(a.host)}</span>}
        </button>
      );
    });
  const loose = all.filter((a) => !a.group && (!find || hit(a.name)));
  return (
    <>
      <div class="row arrange">
        <input
          class="field"
          type="search"
          aria-label="Search groups and apps"
          placeholder="Search groups and apps"
          value={words}
          onInput={(e) => {
            setWords(e.currentTarget.value);
            show(0);
          }}
        />
        <span class="grow" />
        <button type="button" class="button" onClick={add}>
          Add a group
        </button>
      </div>
      <p class="mute">Drag a group, or use its arrows, to change the order. Tap apps to pick them, then choose where they go.</p>
      <div class="panel" data-rows ref={list}>
        {!page.length && !loose.length && <p class="nothing mute">No group or app matches.</p>}
        {page.map((n, row) => {
          const mine = all.filter((a) => a.group === n),
            i = names.indexOf(n);
          return (
            <div
              key={n}
              data-row
              class={`team ${drag.from === row ? 'held-row' : ''} ${drag.from >= 0 && drag.gap === row ? 'drop-above' : ''} ${drag.from >= 0 && drag.gap === page.length && row === page.length - 1 ? 'drop-below' : ''}`}
            >
              {!find && (
                <span class="grip" title="Drag to move" {...drag.handle(row)}>
                  <Grip />
                </span>
              )}
              <input class="field" aria-label={`Name of the group ${n}`} value={n} onChange={(e) => rename(n, e.currentTarget.value)} />
              <div class="chips">
                {chips(mine)}
                {!mine.length && <span class="mute small">Empty. It won’t show on the dashboard.</span>}
              </div>
              <div class="shift">
                {!mine.length && (
                  <button
                    type="button"
                    class="tool"
                    aria-label={`Remove the empty group ${n}`}
                    onClick={() => arrange(names.filter((x) => x !== n))}
                  >
                    <Cross />
                  </button>
                )}
                <button type="button" class="tool" aria-label={`Move ${n} up`} disabled={!i} onClick={() => shift(i, -1)}>
                  ↑
                </button>
                <button
                  type="button"
                  class="tool"
                  aria-label={`Move ${n} down`}
                  disabled={i === names.length - 1}
                  onClick={() => shift(i, 1)}
                >
                  ↓
                </button>
              </div>
            </div>
          );
        })}
        {loose.length > 0 && (
          <div class="team">
            <strong class="loose">{NONE}</strong>
            <div class="chips">{chips(loose)}</div>
          </div>
        )}
      </div>
      {pager}
      <Blocks
        blocks={[
          {
            rows: [
              {
                kind: 'pick',
                label: 'New apps join a group by',
                value: g.by,
                options: options({
                  label: 'Docker Compose project or label',
                  word: 'The first word of their name',
                  none: 'I’ll sort them myself',
                }),
                set: (v) => edit((s) => (s.groups.by = v)),
              },
            ],
          },
        ]}
      />
      {picked.length > 0 && (
        <div class="move">
          <strong class="grow">
            {picked.length === 1 ? `${all.find((a) => a.key === picked[0])?.name} picked` : `${plural(picked.length, 'app')} picked`}
          </strong>
          <select
            class="field"
            aria-label="Move to"
            value=""
            onChange={(e) => {
              if (e.currentTarget.value) move(e.currentTarget.value, picked);
              setPicked([]);
            }}
          >
            <option value="">Move to…</option>
            {names.map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </select>
          <button type="button" class="button" onClick={() => setPicked([])}>
            Cancel
          </button>
        </div>
      )}
    </>
  );
}
