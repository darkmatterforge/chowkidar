// The rows every settings page is built from. A page only describes its rows; how one
// looks, and what hides under "More options", is decided here.

import type { ComponentChildren, JSX } from 'preact';
import { useId, useState } from 'preact/hooks';
import { Count, Length, Select, Switch, type Option } from '../parts/controls';

interface Common {
  label: string;
  hint?: string;
  more?: boolean; // under "More options"
}

export type Row = Common &
  (
    | { kind: 'text'; value: string; set: (v: string) => void; placeholder?: string; type?: 'text' | 'password' | 'time' | 'date' | 'datetime-local' | 'url' }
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
  rows: Row[];
}

export function Blocks(p: { blocks: Block[] }): JSX.Element {
  return (
    <>
      {p.blocks.map((b, i) => (
        <BlockView key={(b.title ?? '') + i} block={b} />
      ))}
    </>
  );
}

function BlockView({ block }: { block: Block }): JSX.Element {
  const [all, setAll] = useState(false), hidden = block.rows.some((r) => r.more);
  return (
    <div class="panel">
      {block.title && <h3>{block.title}</h3>}
      {block.rows.filter((r) => all || !r.more).map((r) => (
        <RowView key={r.label} row={r} />
      ))}
      {hidden && (
        <button type="button" class="more" aria-expanded={all} onClick={() => setAll(!all)}>
          {all ? 'Fewer options' : 'More options'}
        </button>
      )}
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
    <div class="setting">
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
      return <input class="field" id={id} {...({ type: row.type ?? 'text' } as { type: 'text' })} autocomplete={row.type === 'password' ? 'new-password' : 'off'} spellcheck={false} placeholder={row.placeholder} value={row.value} onInput={(e) => row.set(e.currentTarget.value)} onFocus={(e) => row.type === 'password' && e.currentTarget.select()} />;
    case 'long':
      return <textarea class="field code" id={id} rows={4} spellcheck={false} placeholder={row.placeholder} value={row.value} onInput={(e) => row.set(e.currentTarget.value)} />;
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
  if (!p.options.length) return <span class="mute">{p.none ?? 'None yet'}</span>;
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
export function Cards(p: { label: string; value: string; options: { value: string; title: string; text: string; picture?: JSX.Element }[]; pick: (v: string) => void }): JSX.Element {
  return (
    <div role="radiogroup" aria-label={p.label} class="cards">
      {p.options.map((o) => (
        <button key={o.value} type="button" role="radio" aria-checked={o.value === p.value} onClick={() => p.pick(o.value)}>
          {o.picture}
          <span class="radio">{o.title}</span>
          <span class="mute">{o.text}</span>
        </button>
      ))}
    </div>
  );
}
