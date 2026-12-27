// The rows every settings page is built from. A page only describes its rows, in blocks;
// how one looks is decided here. Blocks of a long page are spread over tabs.

import type { ComponentChildren, JSX } from 'preact';
import { useId, useState } from 'preact/hooks';
import { Count, Length, type Option, Select, Switch } from '../parts/controls';
import { Turn } from '../parts/icons';

interface Common {
  label: string;
  hint?: string;
}

export type Row = Common &
  (
    | {
        kind: 'text';
        value: string;
        set: (v: string) => void;
        placeholder?: string;
        type?: 'text' | 'password' | 'time' | 'date' | 'datetime-local' | 'url';
      }
    | { kind: 'long'; value: string; set: (v: string) => void; placeholder?: string }
    | { kind: 'pick'; value: string; options: Option[]; set: (v: string) => void }
    | { kind: 'switch'; value: boolean; set: (v: boolean) => void }
    | { kind: 'length'; value: string; set: (v: string) => void; none?: string }
    | { kind: 'count'; value: number; set: (v: number) => void; none?: string; min?: number }
    | { kind: 'many'; value: string[]; options: Option[]; set: (v: string[]) => void; none?: string }
    | { kind: 'button'; button: string; press: () => void; red?: boolean; disabled?: boolean }
    | { kind: 'wide'; body: () => ComponentChildren }
  );

export interface Block {
  title?: string;
  tab?: string; // when a page has several
  folded?: boolean; // closed until its title is pressed, for what most people never change
  rows: Row[];
}

/** Which tab is open. The address keeps it, so a refresh comes back to it. */
export function useTab(names: string[]): [string, (name: string) => void] {
  const slug = (name: string) => name.toLowerCase().replaceAll(' ', '-');
  const [at, setAt] = useState(() => names.find((n) => `#${slug(n)}` === location.hash) ?? names[0] ?? '');
  const open = (name: string) => {
    history.replaceState(null, '', `#${slug(name)}`);
    setAt(name);
  };
  return [names.includes(at) ? at : (names[0] ?? ''), open];
}

export function Tabs(p: { names: string[]; at: string; open: (name: string) => void }): JSX.Element | null {
  if (p.names.length < 2) return null;
  return (
    <div role="group" aria-label="Section" class="tabs">
      {p.names.map((n) => (
        <button key={n} type="button" aria-pressed={n === p.at} onClick={() => p.open(n)}>
          {n}
        </button>
      ))}
    </div>
  );
}

export function Blocks(p: { blocks: Block[] }): JSX.Element {
  const names = [...new Set(p.blocks.map((b) => b.tab ?? ''))],
    [at, open] = useTab(names);
  return (
    <>
      <Tabs names={names} at={at} open={open} />
      {p.blocks
        .filter((b) => (b.tab ?? '') === at)
        .map((b, i) => (
          <BlockView key={(b.title ?? '') + i} block={b} />
        ))}
    </>
  );
}

function BlockView({ block }: { block: Block }): JSX.Element {
  if (block.folded)
    return (
      <details class="panel">
        <summary>
          <Turn />
          {block.title}
        </summary>
        {block.rows.map((r) => (
          <RowView key={r.label} row={r} />
        ))}
      </details>
    );
  return (
    <div class="panel">
      {block.title && <h3>{block.title}</h3>}
      {block.rows.map((r) => (
        <RowView key={r.label} row={r} />
      ))}
    </div>
  );
}

export function RowView({ row }: { row: Row }): JSX.Element {
  const id = useId();
  if (row.kind === 'wide')
    return (
      <div class="setting whole">
        <div class="setting-label">
          <strong>{row.label}</strong>
          {row.hint && <p>{row.hint}</p>}
        </div>
        {row.body()}
      </div>
    );
  return (
    <div class={row.kind === 'switch' ? 'setting on-off' : 'setting'}>
      <div class="setting-label">
        <label for={id}>{row.label}</label>
        {row.hint && <p>{row.hint}</p>}
      </div>
      <div class={row.kind === 'switch' || row.kind === 'button' ? 'setting-value slim' : 'setting-value'}>
        <Value row={row} id={id} />
      </div>
    </div>
  );
}

function Value({ row, id }: { row: Exclude<Row, { kind: 'wide' }>; id: string }): JSX.Element {
  switch (row.kind) {
    case 'text':
      return (
        <input
          class="field"
          id={id}
          {...({ type: row.type ?? 'text' } as { type: 'text' })}
          autocomplete={row.type === 'password' ? 'new-password' : 'off'}
          spellcheck={false}
          placeholder={row.placeholder}
          value={row.value}
          onInput={(e) => row.set(e.currentTarget.value)}
          onFocus={(e) => row.type === 'password' && e.currentTarget.select()}
        />
      );
    case 'long':
      return (
        <textarea
          class="field code"
          id={id}
          rows={4}
          spellcheck={false}
          placeholder={row.placeholder}
          value={row.value}
          onInput={(e) => row.set(e.currentTarget.value)}
        />
      );
    case 'pick':
      return <Select id={id} value={row.value} options={row.options} pick={row.set} />;
    case 'switch':
      return <Switch id={id} on={row.value} flip={() => row.set(!row.value)} />;
    case 'length':
      return <Length id={id} span={row.value} set={row.set} none={row.none} />;
    case 'count':
      return <Count id={id} value={row.value} set={row.set} none={row.none} min={row.min} />;
    case 'many':
      return <Many id={id} value={row.value} options={row.options} set={row.set} none={row.none} />;
    case 'button':
      return (
        <button type="button" id={id} class={row.red ? 'button red' : 'button'} disabled={row.disabled} onClick={row.press}>
          {row.button}
        </button>
      );
  }
}

/** Several of a list. None of them can have a meaning of its own. */
function Many(p: { id: string; value: string[]; options: Option[]; none?: string; set: (v: string[]) => void }): JSX.Element {
  if (!p.options.length) return <span class="mute">{p.none ?? 'None available'}</span>;
  return (
    <div id={p.id} class="many">
      {p.options.map((o) => {
        const on = p.value.includes(o.value);
        return (
          <label key={o.value} class="tick">
            <input type="checkbox" checked={on} onChange={() => p.set(on ? p.value.filter((v) => v !== o.value) : [...p.value, o.value])} />
            {o.label}
          </label>
        );
      })}
      {p.none && !p.value.length && <span class="mute small">{p.none}</span>}
    </div>
  );
}

/** Large choices with a line of explanation each, and maybe a picture. */
export function Cards(p: {
  label: string;
  value: string;
  options: { value: string; title: string; text: string; picture?: JSX.Element; badge?: JSX.Element | null }[];
  pick: (v: string) => void;
}): JSX.Element {
  return (
    <div role="radiogroup" aria-label={p.label} class="cards">
      {p.options.map((o) => (
        <button key={o.value} type="button" role="radio" aria-checked={o.value === p.value} onClick={() => p.pick(o.value)}>
          {o.picture}
          <span class="radio">
            {o.badge}
            {o.title}
          </span>
          <span class="mute">{o.text}</span>
        </button>
      ))}
    </div>
  );
}
