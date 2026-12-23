// A box to write a script in, with examples to start from, a copy button and a dry run.

import type { JSX } from 'preact';
import { useId, useState } from 'preact/hooks';
import type { Trial } from '../api/types';
import { api } from '../api/client';
import { saved } from '../lib/settings';
import { runFile } from '../settings/lists';
import { say } from '../parts/controls';
import type { Template } from './templates';

export function ScriptBox(p: { label: string; hint: string; value: string; set: (v: string) => void; templates: Template[]; on?: { host: string; name: string } }): JSX.Element {
  const id = useId(), [out, setOut] = useState<Trial | null>(null), [busy, setBusy] = useState(false);
  const files = (saved.value?.settings.scripts ?? []).filter((s) => !s.off);
  const start = (v: string) => {
    const t = p.templates.find((x) => x.name === v)?.text ?? (files.find((f) => f.id === v) && runFile(files.find((f) => f.id === v)!.path));
    if (t) p.set(t);
  };
  const copy = () => navigator.clipboard.writeText(p.value).then(() => say('Copied.'), () => say('The browser didn’t allow copying.'));
  const run = async () => {
    setBusy(true);
    try {
      setOut(await api.tryScript(p.on?.host ?? '', p.on?.name ?? '', p.value));
    } catch (e) {
      say((e as Error).message);
    }
    setBusy(false);
  };
  return (
    <div class="script">
      <div class="row">
        <label for={id}>{p.label}</label>
        <select class="field" aria-label="Start from" value="" onChange={(e) => start(e.currentTarget.value)}>
          <option value="">Start from…</option>
          {files.length > 0 && (
            <optgroup label="Your scripts">
              {files.map((f) => (
                <option key={f.id} value={f.id}>
                  {f.name}
                </option>
              ))}
            </optgroup>
          )}
          <optgroup label="Examples">
            {p.templates.map((t) => (
              <option key={t.name}>{t.name}</option>
            ))}
          </optgroup>
        </select>
      </div>
      <textarea class="field code" id={id} rows={9} spellcheck={false} value={p.value} onInput={(e) => p.set(e.currentTarget.value)} />
      <p class="mute small">{p.hint}</p>
      <div class="row start">
        <button type="button" class="button" disabled={busy || !p.value.trim()} onClick={run}>
          {busy ? 'Running…' : 'Dry run'}
        </button>
        <button type="button" class="button" disabled={!p.value.trim()} onClick={copy}>
          Copy
        </button>
        {out && <span class={out.ok ? 'note good' : 'note bad'}>{out.why}</span>}
      </div>
      {out?.output && <pre class="said">{out.output}</pre>}
    </div>
  );
}
