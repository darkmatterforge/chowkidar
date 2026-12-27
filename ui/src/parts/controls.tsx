// The small controls every page is made of.

import { signal } from '@preact/signals';
import type { ComponentChildren, JSX } from 'preact';
import { useEffect, useRef, useState } from 'preact/hooks';
import { fromSpan, readLength, sayLength, toSpan } from '../lib/time';
import type { Bars } from '../lib/uptime';

export type Option = { value: string; label: string };
export const options = (o: Record<string, string>): Option[] => Object.entries(o).map(([value, label]) => ({ value, label }));

export function Switch(p: { on: boolean; label?: string; id?: string; flip: () => void }): JSX.Element {
  return (
    <button type="button" id={p.id} role="switch" aria-checked={p.on} aria-label={p.label} class="switch" onClick={p.flip}>
      <span />
    </button>
  );
}

/** A few choices side by side, one of them picked. */
export function Choice(p: { label: string; value: string; options: Option[]; pick: (v: string) => void }): JSX.Element {
  return (
    <div role="group" aria-label={p.label} class="choice">
      {p.options.map((o) => (
        <button key={o.value} type="button" aria-pressed={o.value === p.value} onClick={() => p.pick(o.value)}>
          {o.label}
        </button>
      ))}
    </div>
  );
}

export function Select(p: { id?: string; label?: string; value: string; options: Option[]; pick: (v: string) => void }): JSX.Element {
  return (
    <select class="field" id={p.id} aria-label={p.label} value={p.value} onChange={(e) => p.pick(e.currentTarget.value)}>
      {p.options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  );
}

/** A length of time in words. What can't be read is marked, and goes nowhere. */
export function Length(p: { id?: string; label?: string; span: string; none?: string; set: (span: string) => void }): JSX.Element {
  const ms = fromSpan(p.span),
    said = !ms && p.none ? p.none : sayLength(ms);
  const [typed, setTyped] = useState<string | null>(null); // null: nothing is being typed
  const read = (text: string) => (p.none && /^(no|none|never|off|always|0)/i.test(text) ? 0 : readLength(text));
  const wrong = typed !== null && read(typed) === null;
  // What is in the box counts, as leaving it can come before the page is drawn again.
  const leave = (text: string) => {
    const length = read(text);
    if (text !== said && length !== null) p.set(toSpan(length));
    setTyped(null);
  };
  return (
    <input
      class="field"
      id={p.id}
      aria-label={p.label}
      aria-invalid={wrong}
      title={wrong ? 'Enter a duration, such as 30 seconds, 5 minutes or 7 days' : undefined}
      value={typed ?? said}
      onInput={(e) => setTyped(e.currentTarget.value)}
      onBlur={(e) => leave(e.currentTarget.value)}
      onKeyDown={(e) => e.key === 'Enter' && e.currentTarget.blur()}
    />
  );
}

/** A whole number, with what an empty or zero one means. */
export function Count(p: {
  id?: string;
  label?: string;
  value: number;
  none?: string;
  min?: number;
  disabled?: boolean;
  set: (n: number) => void;
}): JSX.Element {
  return (
    <input
      class="field"
      id={p.id}
      aria-label={p.label}
      type="number"
      disabled={p.disabled}
      min={p.min ?? 0}
      placeholder={p.none}
      value={!p.value && p.none ? '' : p.value}
      onChange={(e) => p.set(Math.max(p.min ?? 0, Math.round(Number(e.currentTarget.value)) || 0))}
    />
  );
}

/** Bars of uptime, stretched to whatever width there is. */
export function Strip(p: {
  bars: Bars;
  slots: number;
  height: number;
  label?: string;
  class?: string;
  children?: ComponentChildren;
}): JSX.Element {
  return (
    <svg
      class={`strip ${p.class ?? ''}`}
      viewBox={`0 0 ${p.slots} 100`}
      height={p.height}
      preserveAspectRatio="none"
      role={p.label ? 'img' : undefined}
      aria-label={p.label}
      aria-hidden={p.label ? undefined : 'true'}
    >
      <path d={p.bars.ok} fill="var(--ok)" />
      <path d={p.bars.none} fill="var(--none)" />
      <path d={p.bars.down} fill="var(--down)" />
      {p.children}
    </svg>
  );
}

const toast = signal('');
let toastTimer = 0;

/** Says something at the bottom of the page for a moment. */
export function say(text: string): void {
  clearTimeout(toastTimer);
  toast.value = text;
  toastTimer = window.setTimeout(() => (toast.value = ''), 6000);
}

export function Toast(): JSX.Element {
  return (
    <div role="status" class="toast-place">
      {toast.value && <p class="toast">{toast.value}</p>}
    </div>
  );
}

/** Copies text. Browsers offer the clipboard only over https, so there is an older way for
 *  a page at home. */
export async function copy(text: string): Promise<void> {
  const byHand = () => {
    const box = document.createElement('textarea');
    box.value = text;
    (document.querySelector('dialog[open]') ?? document.body).append(box);
    box.select();
    const ok = document.execCommand('copy');
    box.remove();
    return ok;
  };
  const ok = navigator.clipboard ? await navigator.clipboard.writeText(text).then(() => true, byHand) : byHand();
  say(ok ? 'Copied to clipboard.' : 'The browser blocked access to the clipboard.');
}

/** Runs something, and says what went wrong if it did. */
export async function attempt(f: () => Promise<unknown>, done?: string): Promise<boolean> {
  try {
    await f();
    if (done) say(done);
    return true;
  } catch (e) {
    say((e as Error).message);
    return false;
  }
}

interface Question {
  title: string;
  text: string;
  yes: string;
  red: boolean;
  type?: string; // must be typed first
  answer: (yes: boolean) => void;
}
const question = signal<Question | null>(null);

/** Asks before something that can't be undone. */
export const confirm = (q: { title: string; text: string; yes: string; red?: boolean; type?: string }) =>
  new Promise<boolean>((answer) => (question.value = { red: true, ...q, answer }));

export function Confirm(): JSX.Element | null {
  const q = question.value;
  const [typed, setTyped] = useState('');
  useEffect(() => setTyped(''), [q]);
  if (!q) return null;
  const end = (yes: boolean) => {
    question.value = null;
    q.answer(yes);
  };
  return (
    <Dialog title={q.title} close={() => end(false)} small>
      <p>{q.text}</p>
      {q.type && (
        <label class="stack">
          Type {q.type} to confirm
          <input class="field" value={typed} onInput={(e) => setTyped(e.currentTarget.value)} />
        </label>
      )}
      <div class="ends">
        <button type="button" class="button" onClick={() => end(false)}>
          Cancel
        </button>
        <button
          type="button"
          class={q.red ? 'button red' : 'button main'}
          disabled={!!q.type && typed !== q.type}
          onClick={() => end(true)}
        >
          {q.yes}
        </button>
      </div>
    </Dialog>
  );
}

/** A window over the page. Escape and a press outside close it. */
export function Dialog(p: { title: string; close: () => void; small?: boolean; children: ComponentChildren }): JSX.Element {
  const box = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    box.current?.showModal();
  }, []);
  return (
    <dialog
      ref={box}
      class={p.small ? 'dialog small' : 'dialog'}
      aria-label={p.title}
      onCancel={(e) => {
        e.preventDefault();
        p.close();
      }}
      onMouseDown={(e) => e.target === box.current && p.close()}
    >
      <div>
        <header>
          <h2>{p.title}</h2>
        </header>
        {p.children}
      </div>
    </dialog>
  );
}
