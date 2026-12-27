// An agent's own words, one kind of message at a time, with what each will look like.

import type { JSX } from 'preact';
import { useState } from 'preact/hooks';
import type { Agent } from '../api/types';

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

const example = (text: string) => FACTS.reduce((t, [k, , v]) => t.replaceAll(`{{.${k}}}`, v), text);

export function Templates({ agent, set }: { agent: Agent; set: (f: (a: Agent) => void) => void }): JSX.Element {
  const [at, setAt] = useState(KINDS[0]!);
  const all = agent.wording ?? {},
    mine = all[at.key];
  const put = (x: Partial<{ title: string; text: string }>) =>
    set((a) => {
      const words = { title: '', text: '', ...a.wording?.[at.key], ...x },
        { [at.key]: _, ...others } = a.wording ?? {};
      const kept = words.title || words.text ? { ...others, [at.key]: words } : others;
      a.wording = Object.keys(kept).length ? kept : null;
    });
  return (
    <div class="templates">
      <div class="pills" role="group" aria-label="Kind of message">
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
        <textarea
          class="field"
          rows={3}
          value={mine?.text ?? ''}
          placeholder={at.text || 'How long it took'}
          onInput={(e) => put({ text: e.currentTarget.value })}
        />
      </label>
      <div class="pills" role="group" aria-label="Add a fact to the text">
        {FACTS.map(([k, label]) => (
          <button key={k} type="button" onClick={() => put({ text: `${mine?.text ?? ''}{{.${k}}}` })}>
            + {label}
          </button>
        ))}
      </div>
      <p class="mute small">What it will look like</p>
      <div class="bubble" aria-live="polite">
        <strong>{example(mine?.title || at.title)}</strong>
        <p>{example(mine?.text || at.text)}</p>
      </div>
      <button type="button" class="button" disabled={!mine} onClick={() => put({ title: '', text: '' })}>
        Back to Chowkidar’s words
      </button>
    </div>
  );
}
