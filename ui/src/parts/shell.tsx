// What surrounds every page: the header with the bell, and the footer.

import type { ComponentChildren, JSX } from 'preact';
import { useState } from 'preact/hooks';
import { api } from '../api/client';
import type { Alert } from '../api/types';
import { alerts, clock, forget, hello, lookSoon, now, outdated } from '../lib/live';
import { appPath, go, link } from '../lib/router';
import { flipTheme } from '../lib/screen';
import { loadSettings } from '../lib/settings';
import { DAY } from '../lib/time';
import { attempt } from './controls';
import { Back, Bell, Cog, Cross, Leave, Mark, Pause, Play, Theme } from './icons';

export function Shell(p: { page: 'dashboard' | 'settings'; children: ComponentChildren }): JSX.Element {
  const [open, setOpen] = useState(false);
  const unread = alerts.value.filter((a) => !a.read).length;
  const signOut = () => attempt(async () => {
    await api.signOut();
    forget();
    hello.value = await api.hello();
  });
  return (
    <div class="page">
      <header class={`top ${p.page}`}>
        <a class="brand" {...link('/')}>
          <Mark />
          <span>Chowkidar</span>
        </a>
        {p.page !== 'dashboard' && (
          <a class="quiet-link" {...link('/')}>
            <Back size={16} />
            Dashboard
          </a>
        )}
        <span class="grow" />
        <button type="button" class="tool" aria-expanded={open} aria-label={unread ? `Alerts, ${unread} unread` : 'Alerts'} onClick={() => setOpen(!open)}>
          <Bell />
          {unread > 0 && <span class="badge">{unread}</span>}
        </button>
        <button type="button" class="tool" aria-label="Switch light or dark" onClick={flipTheme}>
          <Theme />
        </button>
        {p.page !== 'settings' && (
          <a class="tool" aria-label="Settings" title="Settings" {...link('/settings')}>
            <Cog />
          </a>
        )}
        {!hello.value?.open && (
          <button type="button" class="tool" aria-label="Sign out" title="Sign out" onClick={signOut}>
            <Leave />
          </button>
        )}
        {open && <Alerts close={() => setOpen(false)} />}
      </header>
      {outdated.value && (
        <div class="outdated" role="status">
          <span>Chowkidar was updated while this page was open.</span>
          <button type="button" class="button" onClick={() => location.reload()}>
            Load the new pages
          </button>
        </div>
      )}
      {p.children}
      <footer class="bottom">
        <span>Chowkidar {hello.value?.version}</span>
        <span class="grow">A product by Dark Matter Forge</span>
        <a href="https://github.com/darkmatterforge/chowkidar/issues">Report a problem</a>
      </footer>
    </div>
  );
}

/** Pauses an agent that is in trouble, or lets it go on, without leaving the bell. */
function AgentPause({ alert: a }: { alert: Alert }): JSX.Element {
  const until = (d: Date | null, words: string) => attempt(async () => {
    alerts.value = await api.pauseAgent(a.agent, d);
    await loadSettings();
  }, words).then(lookSoon);
  const t = new Date();
  return (
    <div class="alert-actions">
      {a.paused ? (
        <button type="button" class="button" onClick={() => until(null, 'It can send again.')}>
          <Play />
          Resume
        </button>
      ) : (
        <>
          <button type="button" class="button" onClick={() => until(new Date(t.getTime() + DAY), 'Paused for 24 hours.')}>
            <Pause />
            24 hours
          </button>
          <button type="button" class="button" onClick={() => until(new Date(t.getFullYear(), t.getMonth(), t.getDate() + 1), 'Paused until midnight.')}>
            <Pause />
            Until midnight
          </button>
        </>
      )}
    </div>
  );
}

function Alerts(p: { close: () => void }): JSX.Element {
  const list = alerts.value;
  const did = (what: { gone?: string[]; read?: string[] }) => attempt(async () => (alerts.value = await api.bell(what)));
  const open = (a: Alert) => {
    p.close();
    void did({ read: [a.id] });
    go(a.page || appPath(a.host, a.app));
  };
  return (
    <section class="alerts" aria-label="Alerts">
      <div class="row">
        <h2>Alerts</h2>
        {list.length > 0 && (
          <button type="button" class="text-button" onClick={() => did({ read: list.map((a) => a.id) })}>
            Mark all as read
          </button>
        )}
        <button type="button" class="tool" aria-label="Close alerts" title="Close" onClick={p.close}>
          <Cross />
        </button>
      </div>
      {!list.length && <p class="mute">Nothing needs you.</p>}
      {list.map((a) => (
        <div key={a.id} class="alert">
          <span class={`dot ${a.bad ? 'down' : 'warn'}`} aria-hidden="true" />
          <button type="button" onClick={() => open(a)}>
            <strong>{a.title}</strong>
            <span>{a.text}</span>
            {a.at && <span>{clock.value.when(Date.parse(a.at), now.value)}</span>}
          </button>
          <button type="button" class="tool" aria-label={`Dismiss: ${a.title}`} onClick={() => did({ gone: [a.id] })}>
            <Cross />
          </button>
          {a.agent && <AgentPause alert={a} />}
        </div>
      ))}
    </section>
  );
}
