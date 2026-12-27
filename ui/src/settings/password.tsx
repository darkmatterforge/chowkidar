// The pop-up for changing the password.

import { signal } from '@preact/signals';
import type { JSX } from 'preact';
import { useState } from 'preact/hooks';
import { api } from '../api/client';
import { Dialog, say } from '../parts/controls';

const open = signal(false);
export const openPassword = () => (open.value = true);

export function Password(): JSX.Element | null {
  return open.value ? <Form close={() => (open.value = false)} /> : null;
}

function Form({ close }: { close: () => void }): JSX.Element {
  const [now, setNow] = useState(''),
    [next, setNext] = useState(''),
    [again, setAgain] = useState(''),
    [why, setWhy] = useState('');
  const send = async (e: Event) => {
    e.preventDefault();
    if (next !== again) return setWhy('The two new passwords aren’t the same.');
    try {
      await api.password(now, next);
      say('The password is changed.');
      close();
    } catch (x) {
      setWhy((x as Error).message);
    }
  };
  const box = (label: string, value: string, set: (v: string) => void, fill: 'current-password' | 'new-password') => (
    <label class="stack">
      {label}
      <input class="field" type="password" autocomplete={fill} required value={value} onInput={(e) => set(e.currentTarget.value)} />
    </label>
  );
  return (
    <Dialog title="Change the password" close={close} small>
      <form onSubmit={send}>
        {box('Password now', now, setNow, 'current-password')}
        {box('New password', next, setNext, 'new-password')}
        {box('New password again', again, setAgain, 'new-password')}
        {why && (
          <p role="alert" class="wrong">
            {why}
          </p>
        )}
        <div class="ends">
          <button type="button" class="button" onClick={close}>
            Cancel
          </button>
          <button type="submit" class="button main">
            Change it
          </button>
        </div>
      </form>
    </Dialog>
  );
}
