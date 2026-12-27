// One app: how it is, what happened to it, its versions, and how it is watched.

import type { JSX } from 'preact';
import { useEffect } from 'preact/hooks';
import { api } from '../api/client';
import type { App, Check } from '../api/types';
import { activity, apps, canAct, canChange, checkNames, clock, hostName, lookSoon, now, trouble, watchOnly } from '../lib/live';
import { link } from '../lib/router';
import { narrow } from '../lib/screen';
import { hostOf, loadSettings, onCluster, saved } from '../lib/settings';
import { brief, DAY, fromSpan, plural, sayEvery } from '../lib/time';
import { DOWN, outages, percentUp, sayPercent, spent, strip } from '../lib/uptime';
import { isBad, isHost, kindOf, nameOf, stateWord, toneOf } from '../lib/words';
import { attempt, confirm, Strip } from '../parts/controls';
import { Again, Cross, Halt, Pause, PausedAll, PausedOne, Play } from '../parts/icons';
import { Picture } from '../parts/picture';
import { Charts } from './charts';
import { inSlot } from './feed';
import { back, downThen, leave, period, pickedApp, slots, stretches, tab } from './state';
import { Cursor, Scrubber } from './timeline';
import { UpdateCard } from './update';
import { Versions } from './versions';

export function Detail(): JSX.Element {
  const app = pickedApp.value;
  if (!app)
    return (
      <div class="feed">
        <h2>That app isn’t here</h2>
        <p class="mute">It was removed, or it has another name now.</p>
        <button type="button" class="button" onClick={leave}>
          Show everything
        </button>
      </div>
    );
  const tabs = isHost(app) ? ['Overview'] : app.kind ? ['Overview', 'Setup'] : ['Overview', 'Versions', 'Setup'],
    at = tabs.includes(tab.value) ? tab.value : 'Overview';
  return (
    <>
      <Head app={app} />
      <HeldBar app={app} />
      <AloneBar app={app} />
      {isHost(app) ? null : app.kind ? <AnswerBar app={app} /> : <UpdateCard app={app} />}
      {tabs.length > 1 && (
        <div role="group" aria-label="Section" class="tabs">
          {tabs.map((t) => (
            <button key={t} type="button" aria-pressed={t === at} onClick={() => (tab.value = t)}>
              {t}
            </button>
          ))}
        </div>
      )}
      {at === 'Overview' && <Overview app={app} />}
      {at === 'Versions' && <Versions app={app} />}
      {at === 'Setup' && <Setup app={app} />}
    </>
  );
}

const checkOf = (a: App): Check | undefined => (saved.value?.settings.checks ?? []).find((c) => c.id === a.check);

/** How it is, in a sentence. */
function sentence(a: App): string {
  const at = (iso: string | null) => (iso ? Date.parse(iso) : 0),
    tries = checkOf(a)?.maxTries;
  if (back.value) return downThen(a) ? `Down for ${brief(downThen(a))} at this point` : 'Fine at this point';
  const long = a.since ? ` for ${brief(now.value - at(a.since))}` : '';
  if (isHost(a) && a.state !== 'paused')
    return a.state === 'failing'
      ? `Can’t be reached${long}: ${a.why.replace(/[.?!]$/, '')}. Nothing on it is judged or restarted until it answers.`
      : `Reachable, with ${plural(apps.value.filter((x) => x.host === a.host && !isHost(x)).length, 'app')} on it`;
  const next = a.next && at(a.next) > now.value ? ` Next look at ${clock.value.time(at(a.next))}.` : '';
  switch (a.state) {
    case 'failing':
      return a.why === 'unhealthy'
        ? `Unhealthy${long}. It is fixed after enough bad checks in a row.`
        : `${stateWord(a)}${long}: ${a.why}.`;
    case 'fixing':
      return `Being fixed now${a.tries ? `, try ${a.tries}${tries ? ` of ${tries}` : ''}` : ''}.`;
    case 'settling':
      return `Waiting to see if try ${Math.max(a.tries, 1)}${tries ? ` of ${tries}` : ''} helped.${next}`;
    case 'needs-you':
      return `It needs you${long ? `, down${long}` : ''}: ${a.why}.`;
    case 'unknown':
      return `Can’t tell how it is: ${a.why}.`;
    case 'stopped':
      return 'Stopped, and left that way until you start it.';
    case 'paused':
      return 'Not being checked.';
    case '':
      return `No check covers it. Its host says: ${a.why || 'nothing'}.`;
  }
  return a.result === 'starting'
    ? 'Starting, waiting for its first health check.'
    : onCluster(a) && a.why
      ? `Healthy, ${a.why}`
      : 'Healthy';
}

function Head({ app }: { app: App }): JSX.Element {
  const down = app.result === 'stopped' || app.why.startsWith('crashed');
  const may = (action: string) => canAct.value && !app.kind && !app.cannot?.includes(action);
  const press = (action: string, words: string) => attempt(() => api.act(app.host, app.name, action), words).then(lookSoon);
  // The Restart button in a message leads here. It asks, because a link can be opened by accident.
  useEffect(() => {
    if (new URLSearchParams(location.search).get('do') !== 'restart' || !may('restart')) return;
    history.replaceState(null, '', location.pathname);
    void confirm({ title: `Restart ${app.name}?`, text: sentence(app), yes: 'Restart it', red: false }).then((yes) => {
      if (yes) void press('restart', `Restart sent to ${app.name}. It counts as fixed only once it’s healthy.`);
    });
  }, []);
  const pause = () =>
    attempt(async () => {
      await api.pauseApp(app.host, app.name, true);
      await loadSettings();
    }, `Only ${app.name} is paused.`).then(lookSoon);
  return (
    <div class="detail-head">
      <div class="grow">
        <h2>{nameOf(app)}</h2>
        <p class={`long note ${back.value ? (downThen(app) ? 'bad' : 'good') : toneOf(app)}`}>{sentence(app)}</p>
        <p class="mute">
          {app.kind
            ? `${kindOf(app).one}, ${app.address || 'the one Chowkidar runs in'}`
            : `${app.group} on ${hostName(app.host)}${app.keeper ? `, version set by ${app.keeper}` : ''}${app.check ? `, looked after by ${checkNames.value[app.check]}` : ''}`}
        </p>
      </div>
      <div class="actions">
        {isHost(app)
          ? canChange.value && (
              <a class="button" {...link(`/settings/hosts/${app.host}`)}>
                Change this host
              </a>
            )
          : app.kind
            ? canAct.value && (
                <button type="button" class="button main" onClick={() => press('check', `Checking ${app.name} now.`)}>
                  <Again size={16} />
                  Check now
                </button>
              )
            : may(down ? 'start' : 'restart') && (
                <button
                  type="button"
                  class="button main"
                  disabled={app.state === 'fixing' || !!app.doing}
                  onClick={() =>
                    press(
                      down ? 'start' : 'restart',
                      `${down ? 'Start' : 'Restart'} sent to ${app.name}. It counts as fixed only once it’s healthy.`,
                    )
                  }
                >
                  {down ? <Play /> : <Again size={16} />}
                  {down ? 'Start' : 'Restart'}
                </button>
              )}
        {may('stop') && !down && (
          <button
            type="button"
            class="button"
            disabled={app.state === 'fixing' || !!app.doing}
            onClick={() => press('stop', `Stop sent to ${app.name}. It stays stopped until you start it.`)}
          >
            <Halt />
            Stop
          </button>
        )}
        {canAct.value && !back.value && app.check && !app.alone && (
          <button type="button" class="button" onClick={pause}>
            <Pause />
            Pause this app
          </button>
        )}
        {app.state === 'needs-you' && !app.kind && (
          <button type="button" class="button" onClick={() => press('resume', `Watching ${app.name} again, with a fresh count of tries.`)}>
            <Play />
            Resume monitoring
          </button>
        )}
      </div>
      {!narrow.value && (
        <button
          type="button"
          class="tool close"
          aria-label="Close, and show everything’s activity"
          title="Show everything’s activity"
          onClick={leave}
        >
          <Cross size={16} />
        </button>
      )}
    </div>
  );
}

/** Says that it is paused, and whether that is this app alone or its whole check. */
function HeldBar({ app }: { app: App }): JSX.Element | null {
  if (!app.held || back.value || app.doing) return null;
  const check = checkOf(app),
    name = check?.name ?? 'Its check';
  if (!app.alone && !check?.paused)
    return (
      <div class="held" role="status">
        <div class="grow">
          <strong>Nothing is done to it for now</strong>
          <p>{app.held}.</p>
        </div>
      </div>
    );
  const mates = apps.value.filter((a) => a.check === app.check).length;
  const resume = () =>
    attempt(
      async () => {
        if (app.alone) await api.pauseApp(app.host, app.name, false);
        else await api.pauseCheck(app.check, false);
        await loadSettings();
      },
      `${app.alone ? app.name : name} carries on from where it was.`,
    ).then(lookSoon);
  return (
    <div class="held" role="status">
      {app.alone ? <PausedOne /> : <PausedAll />}
      <div class="grow">
        <strong>{app.alone ? `Only ${app.name} is paused` : `Paused with ${name}`}</strong>
        <p>
          {app.alone
            ? `Nothing will check it, restart it or message you about it. ${check?.paused ? `${name} is paused too.` : 'Your other apps carry on.'}`
            : `You paused the whole check, so ${mates > 1 ? `all ${mates} of its apps wait` : 'it waits'}. Apps with a check of their own carry on.`}
        </p>
      </div>
      {canAct.value && (
        <button type="button" class="button" onClick={resume}>
          <Play />
          {app.alone || mates < 2 ? `Resume ${app.alone ? app.name : name}` : `Resume all ${mates}`}
        </button>
      )}
    </div>
  );
}

/** Says why nobody brings a broken app back, or it looks as if Chowkidar forgot about it. */
function AloneBar({ app }: { app: App }): JSX.Element | null {
  const broken = isBad(app) || app.result === 'bad' || app.result === 'restarting';
  if (!broken || back.value || isHost(app) || app.kind || app.held || (app.state && !watchOnly.value)) return null;
  return (
    <div class="held" role="status">
      <div class="grow">
        <strong>Chowkidar won’t restart it by itself</strong>
        <p>
          {app.state
            ? 'This copy only watches: it restarts nothing and tells nobody.'
            : 'No check covers it, so you see how it is, but nothing restarts it and nobody is told.'}
        </p>
      </div>
      {!app.state && canChange.value && (
        <a class="button" {...link(newCheckFor(app))}>
          Add a check for it
        </a>
      )}
    </div>
  );
}

const newCheckFor = (app: App) => `/settings/checks/new?for=${encodeURIComponent(app.name)}`;

/** For something outside Docker: what its last answer was. */
function AnswerBar({ app }: { app: App }): JSX.Element {
  return (
    <div class={isBad(app) ? 'answer red' : 'answer'}>
      <strong>{app.result === 'good' ? 'Its last answer was good' : app.why ? `The last look: ${app.why}` : 'No answer yet'}</strong>
      {(app.facts ?? []).map((f) => (
        <span key={f.name}>
          {f.name}: <b>{f.value}</b>
        </span>
      ))}
    </div>
  );
}

const SPANS: [string, number][] = [
  ['24 hours', DAY],
  ['7 days', 7 * DAY],
  ['30 days', 30 * DAY],
  ['90 days', 90 * DAY],
];

function Overview({ app }: { app: App }): JSX.Element {
  const list = stretches(app),
    end = slots.value.now,
    start = slots.value.from(0),
    up = percentUp(list, start, end),
    c = clock.value;
  const mine = activity.value.filter((h) => h.host === app.host && h.app === app.name);
  const updates = mine
    .filter((h) => h.sort === 'update')
    .map((h) => Math.floor((h.at - start) / slots.value.width))
    .filter((i) => i >= 0);
  return (
    <div class="overview">
      <p class="uptime">
        <span>{up === null ? 'Not measured' : `${sayPercent(up)} up`}</span>
        <span class="mute">over {period.value.words}</span>
      </p>
      <div class="over tall">
        <Strip
          bars={strip(list, slots.value)}
          slots={slots.value.count}
          height={62}
          label={`${sayPercent(up)} uptime over ${period.value.words}`}
        />
        <Cursor frame />
        <Scrubber label={`Look back in time for ${nameOf(app)}`} />
      </div>
      <svg class="marks" viewBox={`0 0 ${slots.value.count} 10`} height="10" preserveAspectRatio="none" aria-hidden="true">
        <path d={[...new Set(updates)].map((i) => `M${i + 0.5} 0l.7 10h-1.4z`).join('')} fill="var(--up)" />
      </svg>
      <div class="row small mute">
        <span>{c.when(start, end)}</span>
        <span>Now</span>
      </div>
      <div class="columns">
        <div class="wide">
          <h3>Activity</h3>
          {!mine.length && <p class="mute">Nothing in the last 90 days. No problems, restarts or updates.</p>}
          {mine.slice(0, 40).map((h) => (
            <div key={h.id} class={inSlot(h) ? 'event on' : 'event'}>
              <Picture of={h.look} />
              <div class="grow">
                <div class="row">
                  <strong>{h.title}</strong>
                  <span class="mute small">{c.when(h.at, end)}</span>
                </div>
                <div class={h.bad ? 'say bad' : 'say'}>{h.text}</div>
                {h.said && (
                  <pre class="said" role="note" aria-label="What the script printed">
                    {h.said}
                  </pre>
                )}
              </div>
            </div>
          ))}
        </div>
        <div class="thin">
          <table>
            <thead>
              <tr>
                <th scope="col">Last</th>
                <th scope="col">Up</th>
                <th scope="col">Problems</th>
                <th scope="col">Down</th>
              </tr>
            </thead>
            <tbody>
              {SPANS.map(([name, length]) => {
                const down = spent(list, DOWN, end - length, end),
                  pct = percentUp(list, end - length, end);
                return (
                  <tr key={name}>
                    <th scope="row">{name}</th>
                    <td>
                      <b>{sayPercent(pct)}</b>
                    </td>
                    <td>{pct === null ? 'n/a' : outages(list, end - length, end)}</td>
                    <td>{pct === null ? 'n/a' : down ? brief(down) : 'None'}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {!isHost(app) && <Charts app={app} />}
        </div>
      </div>
    </div>
  );
}

const ACTION: Record<string, string> = {
  '': 'Only tell me',
  restart: 'Restart it',
  start: 'Start it',
  stop: 'Stop it',
  script: 'Run a script',
};

function Setup({ app }: { app: App }): JSX.Element {
  const c = checkOf(app),
    agents = saved.value?.settings.agents ?? [];
  const told = agents.filter((a) => !a.off && (a.everyCheck || c?.tell?.includes(a.id)));
  const rows: [string, string][] = [
    ['Group', app.group],
    ['Check', c?.name ?? 'None'],
    ...(app.kind
      ? []
      : ([
          ['Host', hostName(app.host)],
          ['Image', app.image],
        ] as [string, string][])),
  ];
  if (c)
    rows.push(
      [
        'When it fails',
        c.action && (hostOf(app.host)?.handsOff || app.cannot?.includes(c.action))
          ? 'Only tell me, because its host allows no fixes'
          : c.fixApp.name && c.action === 'restart'
            ? `Restart ${c.fixApp.name}`
            : (ACTION[c.action] ?? c.action),
      ],
      [
        'How it’s checked',
        app.kind
          ? `${kindOf(app).one}, ${app.address}`
          : c.healthScript
            ? 'Your own health script'
            : onCluster(app)
              ? 'How many of its copies are ready'
              : 'Docker’s own health status',
      ],
      ['Checked every', sayEvery(fromSpan(c.every))],
      ['Gives up after', c.maxTries ? `${c.maxTries} tries` : 'Never'],
      ['Counts as fixed after', `${c.goodChecks} good checks`],
      ['Tells', told.map((a) => a.name + (trouble.value[a.id] ? ' (in trouble)' : '')).join(', ') || 'No one'],
    );
  return (
    <div class="setup">
      <dl>
        {rows.map(([k, v]) => (
          <div key={k}>
            <dt>{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
      </dl>
      {canChange.value && (
        <a class="button" {...link(c ? `/settings/checks/${c.id}` : newCheckFor(app))}>
          {c ? 'Change this check' : 'Add a check for it'}
        </a>
      )}
    </div>
  );
}
