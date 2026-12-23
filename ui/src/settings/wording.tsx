// The editor for an agent's own words, one kind of message at a time.

import type { JSX } from 'preact';
import { useState } from 'preact/hooks';
import { signal } from '@preact/signals';
import type { Agent } from '../api/types';
import { Dialog } from '../parts/controls';

interface Kind {
  key: string;
  name: string;
  title: string;
  text: string;
}

/** The kinds, with what Chowkidar says by itself. The keys are those internal/tell reads. */
const KINDS: Kind[] = [
  { key: 'unhealthyDetected', name: 'Something breaks', title: '{{.ContainerName}} is unhealthy', text: 'Trying to fix it.' },
  { key: 'retrying', name: 'It is being fixed', title: '{{.ContainerName}} is unhealthy', text: 'Trying to fix it, try {{.Cycle}}.' },
  { key: 'containerRecovered', name: 'It is fine again', title: '{{.ContainerName}} is fine again', text: '' },
  { key: 'retryLimit', name: 'It couldn’t be fixed', title: '{{.ContainerName}} needs you', text: '{{.Reason}}' },
];

const FACTS: [string, string, string][] = [
  ['ContainerName', 'App', 'sonarr'],
  ['Reason', 'What is wrong', 'unhealthy, and every try was used'],
  ['RuleName', 'Check', 'Media stack'],
  ['Action', 'Action', 'restart'],
  ['Cycle', 'Tries so far', '3'],
  ['MaxRetries', 'Most tries', '3'],
  ['Cooldown', 'Seconds between tries', '60'],
  ['ExternalHostname', 'Server', 'tower'],
  ['BaseURL', 'Web address', 'https://chowkidar.example.com'],
];

type Change = (f: (a: Agent) => void) => void;
const open = signal<{ agent: Agent; set: Change } | null>(null);
export const openWording = (agent: Agent, set: Change) => (open.value = { agent, set });

const example = (text: string) => FACTS.reduce((t, [k, , v]) => t.replaceAll(`{{.${k}}}`, v), text);

export function Wording(): JSX.Element | null {
  const [at, setAt] = useState(KINDS[0]!);
  const [words, setWords] = useState<Record<string, { title: string; text: string }> | null>(null);
  if (!open.value) return null;
  const { agent, set } = open.value, all = words ?? agent.wording ?? {}, mine = all[at.key], now = { title: mine?.title || at.title, text: mine?.text || at.text };
  const close = () => {
    open.value = null;
    setWords(null);
  };
  const put = (x: Partial<{ title: string; text: string }>) => setWords({ ...all, [at.key]: { title: mine?.title ?? '', text: mine?.text ?? '', ...x } });
  const done = () => {
    const kept = Object.fromEntries(Object.entries(all).filter(([, w]) => w.title || w.text));
    set((a) => (a.wording = Object.keys(kept).length ? kept : null));
    close();
  };
  return (
    <Dialog title={`Words for ${agent.name || 'this agent'}`} close={close}>
      <div class="pills">
        {KINDS.map((k) => (
          <button key={k.key} type="button" aria-pressed={k === at} onClick={() => setAt(k)}>
            {k.name}
            {all[k.key] ? ' (yours)' : ''}
          </button>
        ))}
      </div>
      <label class="stack">
        Title
        <input class="field" value={mine?.title ?? ''} placeholder={at.title} onInput={(e) => put({ title: e.currentTarget.value })} />
      </label>
      <label class="stack">
        Text
        <textarea class="field" rows={3} value={mine?.text ?? ''} placeholder={at.text || 'How long it took'} onInput={(e) => put({ text: e.currentTarget.value })} />
      </label>
      <div class="pills" aria-label="Add a fact to the text">
        {FACTS.map(([k, label]) => (
          <button key={k} type="button" onClick={() => put({ text: `${mine?.text ?? ''}{{.${k}}}` })}>
            + {label}
          </button>
        ))}
      </div>
      <div class="bubble" aria-live="polite">
        <strong>{example(now.title)}</strong>
        <p>{example(now.text)}</p>
      </div>
      <div class="ends">
        <button
          type="button"
          class="text-button"
          disabled={!mine}
          onClick={() => {
            const { [at.key]: _, ...others } = all;
            setWords(others);
          }}
        >
          Back to Chowkidar’s words
        </button>
        <span class="grow" />
        <button type="button" class="button" onClick={close}>
          Cancel
        </button>
        <button type="button" class="button main" onClick={done}>
          Use these
        </button>
      </div>
    </Dialog>
  );
}
