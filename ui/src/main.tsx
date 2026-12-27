// Starts the pages: who is signed in, which page is open, and the loop behind it all.

import '@fontsource-variable/bricolage-grotesque';
import '@fontsource-variable/manrope';
import './styles/base.css';
import './styles/backdrop.css';
import './styles/shell.css';
import './styles/dashboard.css';
import './styles/timeline.css';
import './styles/filters.css';
import './styles/apps.css';
import './styles/detail.css';
import './styles/settings.css';
import './styles/forms.css';
import './styles/lists.css';
import './styles/groups.css';
import './styles/checks.css';

import { computed, signal } from '@preact/signals';
import { type JSX, render } from 'preact';
import { useEffect } from 'preact/hooks';
import { api, session } from './api/client';
import { Dashboard } from './dashboard/dashboard';
import { apps, forget, hello, look, watch } from './lib/live';
import { parts } from './lib/router';
import { wantedTheme } from './lib/screen';
import { loadSettings, saved } from './lib/settings';
import { isBad, isHost } from './lib/words';
import { Backdrop } from './parts/backdrop';
import { Confirm, say, Toast } from './parts/controls';
import { Shell } from './parts/shell';
import { SettingsPage } from './settings/settings';
import { SignIn } from './signin';

const silent = signal('');

async function greet(): Promise<void> {
  try {
    hello.value = await api.hello();
    look.value = hello.value.look;
    wantedTheme.value = hello.value.look.theme;
    silent.value = '';
  } catch (e) {
    silent.value = (e as Error).message;
    setTimeout(greet, 3000);
  }
}

session.lost = () => {
  if (!hello.value?.me) return;
  forget();
  saved.value = null;
  void greet();
};

document.addEventListener('visibilitychange', () => watch(!!hello.value?.me));

/** What the containers behind the pages are called: the apps, and which of them are down. */
const labels = computed(() =>
  apps.value
    .filter((a) => !isHost(a))
    .map((a) => ({ name: a.name.slice(a.name.indexOf('/') + 1), light: isBad(a) ? 'bad' : a.state === 'healthy' ? 'good' : '' }) as const),
);

function App(): JSX.Element | null {
  const inside = !!hello.value?.me;
  useEffect(() => {
    watch(inside);
    if (inside) loadSettings().catch((e: Error) => say(e.message));
  }, [inside]);
  if (silent.value) return <p class="silent">{silent.value} Trying again…</p>;
  if (!hello.value) return null;
  if (!inside)
    return (
      <>
        {!look.value.plain && <Backdrop />}
        <SignIn first={hello.value.first} />
      </>
    );
  const [page] = parts();
  return (
    <>
      {!look.value.plain && <Backdrop labels={labels.value} faint />}
      <Shell page={page === 'settings' ? 'settings' : 'dashboard'}>{page === 'settings' ? <SettingsPage /> : <Dashboard />}</Shell>
      <Toast />
      <Confirm />
    </>
  );
}

void greet();
render(<App />, document.getElementById('app')!);
