// Every check: what it covers, how that is doing, and quick ways to pause or change it.

import { signal } from '@preact/signals';
import type { JSX } from 'preact';
import { api } from '../api/client';
import type { Check } from '../api/types';
import { apps, hostName, lookSoon } from '../lib/live';
import { link } from '../lib/router';
import { change, loadSettings, saved } from '../lib/settings';
import { plural } from '../lib/time';
import { isBad, isWarning } from '../lib/words';
import { attempt, options, Select, Switch } from '../parts/controls';
import { Pause, Play } from '../parts/icons';
import { ACTIONS, ACTIONS_OUTSIDE, kindBy } from './kinds';

const words = signal(''),
  state = signal(''),
  action = signal('any'),
  host = signal('');

const covered = (c: Check) => apps.value.filter((a) => a.check === c.id);
const actionWord = (c: Check) => (c.kind ? ACTIONS_OUTSIDE : ACTIONS)[c.action] ?? c.action;

function status(c: Check): { key: string; text: string; tone: string } {
  const mine = covered(c),
    red = mine.filter(isBad).length,
    orange = mine.filter(isWarning).length;
  if (c.off) return { key: 'off', text: 'Turned off', tone: 'quiet' };
  if (c.paused) return { key: 'paused', text: mine.length > 1 ? `Paused, all ${mine.length} apps wait` : 'Paused', tone: 'quiet' };
  if (red) return { key: 'bad', text: mine.length > 1 ? `${red} of ${mine.length} need attention` : 'Failing', tone: 'bad' };
  if (orange) return { key: 'bad', text: plural(orange, 'warning'), tone: 'warn' };
  return mine.length
    ? { key: 'good', text: 'All healthy', tone: 'good' }
    : { key: 'none', text: c.kind ? 'Not looked at yet' : 'Finds nothing now', tone: 'warn' };
}

export function CheckList(): JSX.Element {
  const s = saved.value!.settings,
    all = s.checks ?? [];
  const agents = (c: Check) =>
    (s.agents ?? [])
      .filter((a) => a.everyCheck || c.tell?.includes(a.id))
      .map((a) => a.name)
      .join(', ') || 'No one';
  const find = words.value.trim().toLowerCase();
  const list = all.filter((c) => {
    const text = [
      c.name,
      kindBy(c.kind).title,
      c.target.address,
      c.group,
      actionWord(c),
      agents(c),
      ...(c.match.names ?? []),
      ...covered(c).map((a) => a.name),
    ]
      .join(' ')
      .toLowerCase();
    return (
      text.includes(find) &&
      (!state.value || status(c).key === state.value) &&
      (action.value === 'any' || c.action === action.value) &&
      (!host.value || !c.hosts?.length || c.hosts.includes(host.value))
    );
  });
  if (!all.length)
    return (
      <div class="panel nothing">
        <p>Nothing is watched yet. The first check can cover every container you have.</p>
        <a class="button main" {...link('/settings/checks/new')}>
          Add a check
        </a>
      </div>
    );
  return (
    <div class="panel">
      <div class="check-tools">
        <input
          class="field"
          type="search"
          aria-label="Search your checks"
          placeholder="Search your checks"
          value={words.value}
          onInput={(e) => (words.value = e.currentTarget.value)}
        />
        <Select
          label="State"
          value={state.value}
          options={options({
            '': 'Any state',
            bad: 'Needs attention',
            good: 'Healthy',
            paused: 'Paused',
            none: 'Finds nothing',
            off: 'Turned off',
          })}
          pick={(v) => (state.value = v)}
        />
        <Select
          label="On failure"
          value={action.value}
          options={options({
            any: 'Any action',
            restart: 'Restart',
            start: 'Start',
            stop: 'Stop',
            script: 'Run a script',
            '': 'Only tell me',
          })}
          pick={(v) => (action.value = v)}
        />
        {s.hosts.length > 1 && (
          <Select
            label="Host"
            value={host.value}
            options={[{ value: '', label: 'Any host' }, ...s.hosts.map((h) => ({ value: h.id, label: h.name }))]}
            pick={(v) => (host.value = v)}
          />
        )}
      </div>
      {list.length > 0 && (
        <div class="check check-head" aria-hidden="true">
          <span />
          <span>Name</span>
          <span>Watches</span>
          <span>When it fails</span>
        </div>
      )}
      {list.map((c) => (
        <CheckRow key={c.id} check={c} tells={agents(c)} />
      ))}
      {!list.length && <p class="nothing mute">No check matches.</p>}
    </div>
  );
}

function CheckRow({ check: c, tells }: { check: Check; tells: string }): JSX.Element {
  const st = status(c),
    mine = covered(c),
    n = mine.length;
  const flip = () =>
    attempt(
      () =>
        change((s) =>
          s.checks
            ?.filter((x) => x.id === c.id)
            .forEach((x) => {
              x.off = !x.off;
            }),
        ),
      c.off ? `${c.name} is on.` : `${c.name} is off.`,
    ).then(lookSoon);
  const pause = () =>
    attempt(async () => {
      await api.pauseCheck(c.id, !c.paused);
      await loadSettings();
    }).then(lookSoon);
  const own =
    c.paused && n > 1
      ? apps.value.filter((a) => a.check !== c.id && a.check && c.match.names?.some((m) => a.name.includes(m))).map((a) => a.name)
      : [];
  return (
    <div class="check">
      <Switch label={`${c.name} on`} on={!c.off} flip={flip} />
      <div>
        <strong>{c.name}</strong>
        <p>{kindBy(c.kind).title}</p>
      </div>
      <div>
        <span>
          {c.kind
            ? c.target.address || kindBy(c.kind).about
            : `${plural(n, 'app')}${c.hosts?.length ? ` on ${c.hosts.map(hostName).join(', ')}` : ''}`}
        </span>
        <p class={`note ${st.tone}`}>{st.text}</p>
        {c.paused && n > 1 && <p>Apps with a check of their own carry on{own.length > 0 && `: ${own.join(', ')}`}</p>}
      </div>
      <div>
        <span>{actionWord(c)}</span>
        <p>Tells {tells}</p>
      </div>
      {!c.off && (
        <button type="button" class="button" onClick={pause}>
          {c.paused ? <Play /> : <Pause />}
          {c.paused ? 'Resume' : 'Pause'}
          {n > 1 && ` all ${n}`}
        </button>
      )}
      <a class="button" {...link(`/settings/checks/${c.id}`)}>
        Edit
      </a>
    </div>
  );
}
