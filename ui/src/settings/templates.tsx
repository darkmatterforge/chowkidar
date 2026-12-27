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

/** The kinds, with Chowkidar's own words. The keys are those internal/tell reads. */
const KINDS: Kind[] = [
  { key: 'unhealthyDetected', name: 'Problem detected', title: '{{.ContainerName}} is unhealthy', text: 'Recovery in progress.' },
  {
    key: 'retrying',
    name: 'Recovery in progress',
    title: '{{.ContainerName}} is unhealthy',
    text: 'Recovery in progress, attempt {{.Cycle}}.',
  },
  { key: 'containerRecovered', name: 'Recovered', title: '{{.ContainerName}} recovered', text: '' },
  { key: 'retryLimit', name: 'Recovery failed', title: '{{.ContainerName}} needs attention', text: '{{.Reason}}' },
];

const FACTS: [string, string, string][] = [
  ['ContainerName', 'App', 'photos'],
  ['Reason', 'Reason', 'unhealthy, all recovery attempts used'],
  ['RuleName', 'Check', 'Media stack'],
  ['Action', 'Action', 'restart'],
  ['Cycle', 'Attempts', '3'],
  ['MaxRetries', 'Maximum attempts', '3'],
  ['Cooldown', 'Delay in seconds', '60'],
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
            {all[k.key] ? ' (custom)' : ''}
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
          placeholder={at.text || 'Duration'}
          onInput={(e) => put({ text: e.currentTarget.value })}
        />
      </label>
      <div class="pills" role="group" aria-label="Insert a value">
        {FACTS.map(([k, label]) => (
          <button key={k} type="button" onClick={() => put({ text: `${mine?.text ?? ''}{{.${k}}}` })}>
            + {label}
          </button>
        ))}
      </div>
      <p class="mute small">Preview</p>
      <div class="bubble" aria-live="polite">
        <strong>{example(mine?.title || at.title)}</strong>
        <p>{example(mine?.text || at.text)}</p>
      </div>
      <button type="button" class="button" disabled={!mine} onClick={() => put({ title: '', text: '' })}>
        Restore default
      </button>
    </div>
  );
}
