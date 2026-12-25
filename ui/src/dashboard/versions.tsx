// The versions of an app: what runs, what is new, and going back.

import type { JSX } from 'preact';
import { api } from '../api/client';
import type { App } from '../api/types';
import { clock, looked, lookSoon, now } from '../lib/live';
import { link } from '../lib/router';
import { change, saved } from '../lib/settings';
import { ago, DAY } from '../lib/time';
import { outages, percentUp, sayPercent } from '../lib/uptime';
import { shortImage } from '../lib/words';
import { attempt, confirm, options, Select } from '../parts/controls';
import { install, updateWord } from './list';
import { stretches } from './state';

const WORSE = 3 * DAY; // how long after an update to compare with before

/** Whether it has broken more since its last update than in the week before. */
function worse(app: App) {
  const last = app.update?.past?.[0];
  if (!last || last.back) return null;
  const at = Date.parse(last.at), list = stretches(app), since = now.value - at;
  const after = outages(list, at, now.value), before = outages(list, at - 7 * DAY, at);
  return since < WORSE && after > before + 1 ? { last, text: `${after} problems since then, against ${before} in the week before` } : null;
}

const goBack = async (app: App, n: number, to: string) => {
  if (await confirm({ title: `Go back to ${shortImage(to)}?`, text: `${app.name} restarts with the version it had before. Newer data it has written stays as it is.`, yes: 'Go back', red: false })) {
    await attempt(() => api.updateBack(app.host, app.name, n), `${app.name} is going back.`);
    lookSoon();
  }
};

const isDatabase = (image: string) => /postgres|postgis|timescale|mysql|mariadb|mongo|redis|valkey|influx|clickhouse|elastic|opensearch/.test(image);

/** The line under an app's name: what it runs, and the one thing to do about it. */
export function VersionBar({ app }: { app: App }): JSX.Element {
  const u = app.update, runs = shortImage(app.image), bad = worse(app);
  const bar = (tone: string, title: string, text: string, button?: JSX.Element) => (
    <div class={`bar ${tone}`}>
      <div class="grow">
        <strong>{title}</strong>
        <p>{text}</p>
      </div>
      {button}
    </div>
  );
  if (app.doing) return bar('blue', 'Updating now', 'The old one is kept until the new one passes 3 health checks.');
  if (u?.approved) return bar('blue', 'Waiting its turn', 'Updates run one at a time.');
  if (bad) return bar('red', `Worse since the update to ${shortImage(bad.last.to)}`, bad.text, <button type="button" class="button" onClick={() => goBack(app, 0, bad.last.from)}>Go back to {shortImage(bad.last.from)}</button>);
  const to = u?.new || u?.bigger;
  if (to && u?.fixed) return bar('', `${shortImage(to)} is available. You’re on ${runs}`, 'Chowkidar may not change this app, so update it where it’s set up.');
  if (to && u?.keeper) {
    const anyway = async () => {
      if (await confirm({ title: `Install ${shortImage(to)} anyway?`, text: `${u.keeper} sets the version of ${app.name}, so it may put the old one back.`, yes: 'Install it', red: false })) await install(app, to);
    };
    return bar('blue', `${shortImage(to)} is available. You’re on ${runs}`, `${u.keeper} sets its version, so change it there.`, <button type="button" class="button" onClick={anyway}>Install anyway</button>);
  }
  if (u?.new)
    return bar('blue', shortImage(u.new) === runs ? `A newer ${runs} is available` : `${shortImage(u.new)} is available. You’re on ${runs}`, 'It goes back by itself if the new one isn’t healthy.', <button type="button" class="button blue" onClick={() => install(app, u.new)}>{updateWord(app)}</button>);
  if (u?.bigger) {
    const big = async () => {
      const text = isDatabase(app.image) ? 'A database can’t always go back once a big version has touched its data. A copy of the data is taken first.' : 'Big versions can change how things work. Read its release notes first.';
      if (await confirm({ title: `Install ${shortImage(u.bigger)}?`, text, yes: 'Install it', red: false })) await install(app, u.bigger);
    };
    return bar('blue', `${shortImage(u.bigger)} is available. You’re on ${runs}`, 'A big version, so it waits for you.', <button type="button" class="button blue" onClick={big}>Install it</button>);
  }
  const last = u?.past?.[0];
  return bar('', `Running ${runs}${u && !u.trouble && !u.noLogin && looked.value ? ', the latest' : ''}`, last ? `${last.back ? 'An update was undone' : 'Updated'} ${clock.value.when(Date.parse(last.at), now.value)}` : 'No updates yet');
}

const RULES = options({ '': 'As in Settings', install: 'Install it by itself', ask: 'Ask me first', tell: 'Only tell me', ignore: 'Don’t look for any' });

export function Versions({ app }: { app: App }): JSX.Element {
  const u = app.update, key = `${app.host}/${app.name}`, rule = saved.value?.settings.updates.apps?.[key] ?? '', list = stretches(app);
  const c = clock.value;
  // each update that stayed ends one version and starts the next; back counts all of them
  const past = (u?.past ?? []).map((x, back) => ({ ...x, back, undone: x.back })).filter((x) => !x.undone);
  const start = (i: number) => (past[i] ? Date.parse(past[i].at) : null);
  const runs = [{ image: app.image, from: start(0), to: now.value, back: -1 }, ...past.map((x, i) => ({ image: x.from, from: start(i + 1), to: start(i)!, back: x.back }))];
  const pick = (v: string) => attempt(() => change((s) => {
    const all = { ...s.updates.apps };
    if (v) all[key] = v;
    else delete all[key];
    s.updates.apps = all;
  }), 'Saved');
  return (
    <div class="versions">
      {u?.noLogin ? (
        <div class="bar">
          <div class="grow">
            <strong>Can’t look for new versions</strong>
            <p>There’s no login for {u.noLogin} yet.</p>
          </div>
          <span title={`No login for ${u.noLogin} yet, so Chowkidar can’t look`}>
            <button type="button" class="button" disabled>
              Look now
            </button>
          </span>
          <a class="button main" {...link('/settings/registries/new')}>
            Add a login
          </a>
        </div>
      ) : (
        <div class="row">
          <span class="mute">{u?.trouble ? `Couldn’t look: ${u.trouble}.` : looked.value ? `Looked for a new version ${ago(now.value - Date.parse(looked.value))}` : 'Hasn’t looked for new versions yet'}</span>
          <button type="button" class="button" onClick={() => attempt(api.look, 'Looking for new versions.').then(lookSoon)}>
            Look now
          </button>
        </div>
      )}
      <label class="inline">
        <strong>When there’s a new version</strong>
        <Select value={rule} options={RULES} pick={pick} />
      </label>
      {(u?.new || u?.bigger) && (
        <button type="button" class="text-button" onClick={() => attempt(() => api.updateSkip(app.host, app.name), 'Skipped. You’ll hear about the next one.').then(lookSoon)}>
          Skip {shortImage(u.new || u.bigger)}
        </button>
      )}
      <div>
        <h3>How each version has run</h3>
        {runs.map((r, i) => {
          const from = r.from ?? now.value - 90 * DAY, n = outages(list, from, r.to);
          return (
            <div key={i} class="version">
              <div class="wide">
                <strong>{shortImage(r.image)}</strong>
                <span class="mute">{r.from ? `From ${c.when(r.from, now.value)}` : i ? `Until ${c.when(r.to, now.value)}` : 'Since Chowkidar has known it'}</span>
              </div>
              <div>
                <strong>{sayPercent(percentUp(list, from, r.to))}</strong>
                <span class="mute">uptime</span>
              </div>
              <div>
                <strong class={n > 2 ? 'note bad' : ''}>{n}</strong>
                <span class="mute">{n === 1 ? 'problem' : 'problems'}</span>
              </div>
              <div class="last">
                {i === 0 ? (
                  <strong class="note good">Running now</strong>
                ) : (
                  i <= 3 && !u?.fixed && (
                    <button type="button" class="button" onClick={() => goBack(app, r.back, r.image)}>
                      Go back to it
                    </button>
                  )
                )}
              </div>
            </div>
          );
        })}
      </div>
      <p class="mute small">An update keeps the old version until the new one passes 3 health checks. If it doesn’t, the old one goes back by itself.</p>
    </div>
  );
}
