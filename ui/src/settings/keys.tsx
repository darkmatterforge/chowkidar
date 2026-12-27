// The keys that let scripts and other apps in. A key is shown only once, right after it is
// made.

import type { JSX } from 'preact';
import { useState } from 'preact/hooks';
import { api } from '../api/client';
import type { Key } from '../api/types';
import { clock, now } from '../lib/live';
import { change, loadSettings } from '../lib/settings';
import { attempt, confirm, copy, options, Select } from '../parts/controls';

const MAY: Record<Key['may'], string> = { look: 'View only', act: 'View, restart, pause and update' };

export function Keys({ keys }: { keys: Key[] }): JSX.Element {
  const [name, setName] = useState(''),
    [may, setMay] = useState<Key['may']>('look'),
    [made, setMade] = useState('');
  const make = async (e: Event) => {
    e.preventDefault();
    await attempt(async () => {
      setMade((await api.makeKey(name, may)).key);
      setName('');
      await loadSettings();
    });
  };
  const remove = async (k: Key) => {
    if (!(await confirm({ title: `Delete ${k.name}?`, text: 'Applications that use this key lose access immediately.', yes: 'Delete' })))
      return;
    await attempt(() => change((s) => (s.signIn.keys = (s.signIn.keys ?? []).filter((x) => x.id !== k.id))), `${k.name} deleted.`);
  };
  return (
    <div class="keys">
      {keys.map((k) => (
        <div key={k.id} class="row">
          <div class="grow">
            <strong>{k.name}</strong>
            <p class="mute small">
              {MAY[k.may]}, created {clock.value.when(Date.parse(k.made), now.value)}
            </p>
          </div>
          <button type="button" class="button" onClick={() => remove(k)}>
            Delete
          </button>
        </div>
      ))}
      <form onSubmit={make}>
        <label class="stack">
          Name
          <input
            class="field"
            required
            value={name}
            placeholder="For example Reporting script"
            onInput={(e) => setName(e.currentTarget.value)}
          />
        </label>
        <label class="stack">
          Access
          <Select value={may} options={options(MAY)} pick={(v) => setMay(v as Key['may'])} />
        </label>
        <button type="submit" class="button main">
          Create key
        </button>
      </form>
      {made && (
        <div class="new-key" role="status">
          <strong>Copy this key now. It won’t be shown again.</strong>
          <code>{made}</code>
          <button type="button" class="button" onClick={() => copy(made)}>
            Copy
          </button>
        </div>
      )}
    </div>
  );
}
