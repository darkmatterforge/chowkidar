// Arranging the groups on the dashboard: press apps to pick them, then say where they go.

import type { JSX } from 'preact';
import { useState } from 'preact/hooks';
import { apps, hostName } from '../lib/live';
import { draft, edit } from '../lib/settings';
import { plural } from '../lib/time';
import { keyOf } from '../lib/uptime';
import { isHost } from '../lib/words';
import { options } from '../parts/controls';
import { Blocks } from './rows';

const NONE = 'No group';

export function Groups(): JSX.Element {
  const [picked, setPicked] = useState<string[]>([]), [added, setAdded] = useState<string[]>([]);
  const g = draft.value!.groups, placed = g.placed ?? {};
  const where = (key: string, now: string) => placed[key] ?? now;
  const all = apps.value.filter((a) => !isHost(a)).map((a) => ({ key: keyOf(a.host, a.name), name: a.name, host: a.host, group: where(keyOf(a.host, a.name), a.group) }));
  const twice = new Set(all.map((a) => a.name).filter((n, i, l) => l.indexOf(n) !== i));
  const order = g.order ?? [], names = [...new Set([...order, ...all.map((a) => a.group).filter(Boolean).sort((a, b) => a.localeCompare(b)), ...added])];
  const move = (to: string, keys: string[]) => edit((s) => (s.groups.placed = { ...s.groups.placed, ...Object.fromEntries(keys.map((k) => [k, to])) }));
  const rename = (from: string, to: string) => {
    if (!to.trim() || to === from) return;
    move(to.trim(), all.filter((a) => a.group === from).map((a) => a.key));
    edit((s) => (s.groups.order = names.map((n) => (n === from ? to.trim() : n))));
    setAdded(added.filter((n) => n !== from));
  };
  const shift = (i: number, by: number) => {
    const next = [...names], [x] = next.splice(i, 1);
    next.splice(i + by, 0, x!);
    edit((s) => (s.groups.order = next));
  };
  const chips = (list: typeof all) =>
    list.map((a) => {
      const on = picked.includes(a.key);
      return (
        <button key={a.key} type="button" aria-pressed={on} onClick={() => setPicked(on ? picked.filter((k) => k !== a.key) : [...picked, a.key])}>
          {a.name}
          {twice.has(a.name) && <span class="mute"> on {hostName(a.host)}</span>}
        </button>
      );
    });
  const loose = all.filter((a) => !a.group);
  return (
    <>
      <p class="mute">Tap apps to pick them, then choose where they go.</p>
      <div class="panel">
        {names.map((n, i) => {
          const mine = all.filter((a) => a.group === n);
          return (
            <div key={n} class="team">
              <input class="field" aria-label={`Name of the group ${n}`} value={n} onChange={(e) => rename(n, e.currentTarget.value)} />
              <div class="chips">
                {chips(mine)}
                {!mine.length && <span class="mute small">Empty. It won’t show on the dashboard.</span>}
              </div>
              <div class="shift">
                <button type="button" class="tool" aria-label={`Move ${n} up`} disabled={!i} onClick={() => shift(i, -1)}>
                  ↑
                </button>
                <button type="button" class="tool" aria-label={`Move ${n} down`} disabled={i === names.length - 1} onClick={() => shift(i, 1)}>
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
        <button type="button" class="more" onClick={() => setAdded([...added, `New group${names.includes('New group') ? ` ${names.length}` : ''}`])}>
          Add a group
        </button>
      </div>
      <Blocks blocks={[{ rows: [{ kind: 'pick', label: 'New apps join a group by', value: g.by, options: options({ label: 'Docker Compose project or label', word: 'The first word of their name', none: 'I’ll sort them myself' }), set: (v) => edit((s) => (s.groups.by = v)) }] }]} />
      {picked.length > 0 && (
        <div class="move">
          <strong class="grow">{picked.length === 1 ? `${all.find((a) => a.key === picked[0])?.name} picked` : `${plural(picked.length, 'app')} picked`}</strong>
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
