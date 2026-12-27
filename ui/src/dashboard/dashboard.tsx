// The first page: how everything is doing, now and at any moment before.

import type { JSX } from 'preact';
import { useEffect, useState } from 'preact/hooks';
import { api } from '../api/client';
import {
  activity,
  apps,
  canAct,
  canChange,
  checkNames,
  clock,
  hostName,
  loaded,
  lookSoon,
  now,
  openWindows,
  problem,
  updated,
  waiting,
  watchOnly,
} from '../lib/live';
import { link } from '../lib/router';
import { narrow, phone } from '../lib/screen';
import { saved } from '../lib/settings';
import { ago, plural } from '../lib/time';
import { PERIODS } from '../lib/uptime';
import { isBad, isHost } from '../lib/words';
import { attempt, Choice } from '../parts/controls';
import { Again, Back, Pause } from '../parts/icons';
import { Picture } from '../parts/picture';
import { Detail } from './detail';
import { Feed } from './feed';
import { List } from './list';
import {
  activeState,
  back,
  filtersOpen,
  found,
  leave,
  leaveTo,
  lookBack,
  openActivity,
  opened,
  openFilters,
  period,
  picked,
  pickPeriod,
  sheet,
  slotWords,
  state,
  states,
} from './state';
import { Timeline } from './timeline';

export function Dashboard(): JSX.Element {
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const typing = /INPUT|SELECT|TEXTAREA/.test(document.activeElement?.tagName ?? '');
      if (e.key === 'Escape' && sheet.value) leave();
      else if (e.key === 'Escape' && filtersOpen.value && phone.value) openFilters(false);
      else if (e.key === '/' && !typing) {
        e.preventDefault();
        document.getElementById('find')?.focus();
      }
    };
    window.addEventListener('keydown', key);
    return () => window.removeEventListener('keydown', key);
  }, []);
  if (!loaded.value) return <main class="silent">{problem.value || 'Looking at everything…'}</main>;
  if (apps.value.every((a) => isHost(a) && !isBad(a))) return waiting.value ? <Waiting /> : <Empty />;
  const latest = activity.value[0];
  return (
    <main>
      <h1 class="unseen">Dashboard</h1>
      {problem.value && (
        <p role="alert" class="offline">
          {problem.value} What you see is from {clock.value.when(updated.value, Date.now())}.
        </p>
      )}
      <Maintenance />
      <div class="dash-top">
        <States />
        <div class="dash-tools">
          {canAct.value && <CheckNow />}
          <Choice
            label="Period"
            value={period.value.key}
            options={PERIODS.map((p) => ({ value: p.key, label: phone.value ? p.key : p.label }))}
            pick={pickPeriod}
          />
        </div>
      </div>
      <Timeline />
      {back.value && (
        <div class="looking-back">
          <strong>Looking back at {slotWords.value}</strong>
          <button type="button" class="button" onClick={() => lookBack(null)}>
            Return to live
          </button>
        </div>
      )}
      {narrow.value && latest && (
        <button
          type="button"
          class="latest"
          aria-label={`Open all activity. Latest: ${latest.app || hostName(latest.host)} ${latest.title}`}
          onClick={openActivity}
        >
          <Picture of={latest.look} />
          <span class="cut grow">
            <strong>{latest.app || hostName(latest.host)}</strong> {latest.title.toLowerCase()}
          </span>
          <span class="mute">{clock.value.when(latest.at, now.value).replace('Today ', '')}</span>
        </button>
      )}
      {canChange.value && saved.value && !saved.value.settings.checks?.length && (
        <div class="first-check bar blue">
          <div class="grow">
            <strong>Nothing is being checked yet</strong>
            <p>These are the apps Chowkidar found. Add a check to have them watched and fixed.</p>
          </div>
          <a class="button main" {...link('/settings/checks/new')}>
            Add a check
          </a>
        </div>
      )}
      <div class="halves">
        <List />
        <Side />
      </div>
    </main>
  );
}

/** The right half: one app, or everything that happened. On a narrow screen it slides over. */
function Side(): JSX.Element | null {
  if (narrow.value && !sheet.value) return null;
  const inner = picked.value ? <Detail key={picked.value.host + picked.value.name} /> : <Feed />;
  if (!narrow.value)
    return (
      <section class="side" aria-label="Details and activity">
        {inner}
      </section>
    );
  return (
    <>
      <div class="shade" aria-hidden="true" onClick={leave} />
      <section class="side sheet" aria-label="Details and activity">
        <div class="sheet-top">
          <button type="button" onClick={leave}>
            <Back />
            {leaveTo.value === '/activity' ? 'Activity' : 'Dashboard'}
          </button>
        </div>
        {inner}
      </section>
    </>
  );
}

const MARKS: Record<string, string> = {
  Failing: 'down',
  'Went down': 'down',
  Warning: 'warn',
  Healthy: 'ok',
  'Not checked': 'none',
  Updates: 'up',
};

/** How many apps are in each state. A host counts only while it's in trouble. Pressing one shows only those. */
function States(): JSX.Element {
  const tests = states.value as Record<string, (typeof states.value)['All']>;
  return (
    <div role="group" aria-label="Show apps by state" class="states">
      {Object.keys(tests)
        .filter((k) => !phone.value || k !== 'All')
        .map((k) => {
          const n = found.value.filter((a) => (!isHost(a) || (k !== 'All' && isBad(a))) && tests[k]!(a)).length,
            on = k === activeState.value;
          return (
            <button
              key={k}
              type="button"
              aria-pressed={on}
              class={`${MARKS[k] ?? 'all'} ${n ? '' : 'zero'}`}
              onClick={() => {
                state.value = on ? 'All' : k;
                opened.value = {};
              }}
            >
              <span class="number">{n}</span>
              <span class="name">{k === 'All' ? 'All apps' : k}</span>
            </button>
          );
        })}
    </div>
  );
}

function CheckNow(): JSX.Element {
  const [busy, setBusy] = useState(false),
    [time, setTime] = useState(Date.now());
  useEffect(() => {
    const t = setInterval(() => setTime(Date.now()), 5000);
    return () => clearInterval(t);
  }, []);
  const press = async () => {
    setBusy(true);
    await attempt(() => api.act('', '', 'check'));
    lookSoon();
    setTimeout(() => setBusy(false), 1200);
  };
  const words = busy ? `Checking ${apps.value.filter((a) => !isHost(a)).length} apps` : `Checked ${ago(Math.max(0, time - updated.value))}`;
  return (
    <button
      type="button"
      class="check-now"
      title="Check everything now"
      aria-label={`Check everything now. ${words}`}
      disabled={busy}
      onClick={press}
    >
      <Again class={busy ? 'spin' : ''} />
      <span class="desk">{words}</span>
    </button>
  );
}

/** Says when this copy only watches, and names the maintenance windows that are on, so a quiet dashboard is no surprise. */
function Maintenance(): JSX.Element {
  const and = (l: string[]) => (l.length > 1 ? `${l.slice(0, -1).join(', ')} and ${l.at(-1)}` : l[0]);
  return (
    <>
      {watchOnly.value && (
        <div class="maintenance" role="status">
          <Pause />
          <p class="grow">
            <strong>This copy only watches.</strong> It restarts, updates and sends nothing by itself.
          </p>
        </div>
      )}
      {openWindows.value.map((w) => {
        const what = w.all
          ? 'Everything'
          : and([...(w.hosts ?? []).map(hostName), ...(w.checks ?? []).map((c) => checkNames.value[c] ?? c)]);
        return (
          <div key={w.id} class="maintenance" role="status">
            <Pause />
            <p class="grow">
              <strong>{w.name} is on.</strong> {what ?? 'Nothing'} is left alone until it ends.
            </p>
            {canChange.value && (
              <a class="button" {...link('/settings/maintenance')}>
                Open maintenance
              </a>
            )}
          </div>
        );
      })}
    </>
  );
}

function Waiting(): JSX.Element {
  return (
    <main class="empty">
      <h1>Monitoring starts in {plural(waiting.value, 'second')}</h1>
      <p class="mute">
        Chowkidar gives everything time to boot first.{' '}
        {canChange.value && (
          <>
            You can change this wait in <a {...link('/settings/advanced')}>Settings, Advanced</a>.
          </>
        )}
      </p>
    </main>
  );
}

function Empty(): JSX.Element {
  return (
    <main class="empty">
      <h1>Nothing to watch yet</h1>
      <p class="mute">
        Chowkidar found no apps.{' '}
        {canChange.value ? 'Check that it can reach your hosts, or add something else to watch.' : 'Ask whoever looks after it.'}
      </p>
      {canChange.value && (
        <div class="ends">
          <a class="button" {...link('/settings/hosts')}>
            Hosts
          </a>
          <a class="button main" {...link('/settings/checks/new')}>
            Add a check
          </a>
        </div>
      )}
    </main>
  );
}
