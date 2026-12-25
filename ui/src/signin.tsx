// Signing in, and making the account the first time.

import type { JSX } from 'preact';
import { useState } from 'preact/hooks';
import { api } from './api/client';
import { hello } from './lib/live';
import { bar } from './lib/uptime';
import { Mark } from './parts/icons';

/** The quiet picture at the bottom: ninety days with two bad spells. */
const picture = (() => {
  const bad: Record<number, number> = { 21: 60, 22: 78, 57: 50, 71: 50, 72: 90, 73: 64 };
  let ok = '', down = '';
  for (let i = 0; i < 90; i++) {
    const h = bad[i] ?? 22;
    if (bad[i]) down += bar(i, 100 - h, h);
    else ok += bar(i, 100 - h, h);
  }
  return { ok, down };
})();

export function SignIn(p: { first: boolean }): JSX.Element {
  const [user, setUser] = useState(''), [password, setPassword] = useState(''), [again, setAgain] = useState('');
  const [stay, setStay] = useState(true), [why, setWhy] = useState(''), [busy, setBusy] = useState(false);
  const send = async (e: Event) => {
    e.preventDefault();
    if (p.first && password !== again) return setWhy('The two passwords aren’t the same.');
    setBusy(true);
    try {
      await api.signIn(user, password, stay);
      hello.value = await api.hello();
    } catch (x) {
      setWhy((x as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div class="sign-in">
      <main>
        <form onSubmit={send}>
          <Mark size={62} />
          <h1>{p.first ? 'Set up Chowkidar' : 'Chowkidar'}</h1>
          <p class="mute">{p.first ? 'Make the account you’ll sign in with. Next you’ll say what to watch.' : 'Sign in to see how everything is doing.'}</p>
          <label class="stack">
            Username
            <input class="field" autocomplete="username" autocapitalize="none" required value={user} onInput={(e) => setUser(e.currentTarget.value)} />
          </label>
          <label class="stack">
            Password
            <input class="field" type="password" autocomplete={p.first ? 'new-password' : 'current-password'} required minLength={p.first ? 8 : undefined} value={password} onInput={(e) => setPassword(e.currentTarget.value)} />
          </label>
          {p.first ? (
            <label class="stack">
              Password again
              <input class="field" type="password" autocomplete="new-password" required value={again} onInput={(e) => setAgain(e.currentTarget.value)} />
            </label>
          ) : (
            <label class="tick">
              <input type="checkbox" checked={stay} onChange={(e) => setStay(e.currentTarget.checked)} />
              Keep me signed in for 30 days
            </label>
          )}
          {why && (
            <p role="alert" class="wrong">
              {why}
            </p>
          )}
          <button type="submit" class="button main" disabled={busy}>
            {p.first ? 'Make the account' : 'Sign in'}
          </button>
          {!p.first && hello.value?.sso && (
            <a class="button" href={`/api/sso/start?to=${encodeURIComponent(location.pathname + location.search)}`}>
              Sign in with {hello.value.sso}
            </a>
          )}
        </form>
      </main>
      <svg viewBox="0 0 90 100" height="90" preserveAspectRatio="none" aria-hidden="true">
        <path d={picture.ok} fill="var(--ok)" />
        <path d={picture.down} fill="var(--down)" />
      </svg>
    </div>
  );
}
