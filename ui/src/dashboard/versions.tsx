// The versions of an app: what runs, what is new, and going back.

import type { JSX } from 'preact';
import type { App } from '../api/types';
import { canAct, canChange, clock, looked, now } from '../lib/live';
import { change, saved } from '../lib/settings';
import { ago, DAY } from '../lib/time';
import { outages, percentUp, sayPercent } from '../lib/uptime';
import { shortImage } from '../lib/words';
import { attempt, options, Select } from '../parts/controls';
import { stretches } from './state';
import { goBack, lookNow } from './update';

const RULES = options({
  '': 'As in Settings',
  install: 'Install it by itself',
  ask: 'Ask me first',
  tell: 'Only tell me',
  ignore: 'Don’t look for any',
});

export function Versions({ app }: { app: App }): JSX.Element {
  const u = app.update,
    key = `${app.host}/${app.name}`,
    rule = saved.value?.settings.updates.apps?.[key] ?? '',
    list = stretches(app);
  const c = clock.value;
  // each update that stayed ends one version and starts the next; back counts all of them
  const past = (u?.past ?? []).map((x, back) => ({ ...x, back, undone: x.back })).filter((x) => !x.undone);
  const start = (i: number) => (past[i] ? Date.parse(past[i].at) : null);
  const runs = [
    { image: app.image, from: start(0), to: now.value, back: -1 },
    ...past.map((x, i) => ({ image: x.from, from: start(i + 1), to: start(i)!, back: x.back })),
  ];
  const pick = (v: string) =>
    attempt(
      () =>
        change((s) => {
          const all = { ...s.updates.apps };
          if (v) all[key] = v;
          else delete all[key];
          s.updates.apps = all;
        }),
      'Saved',
    );
  return (
    <div class="versions">
      {canAct.value && looked.value && (u?.new || u?.bigger) && (
        <div class="row">
          <span class="mute">Looked for a new version {ago(now.value - Date.parse(looked.value))}</span>
          <button type="button" class="button" onClick={lookNow}>
            Look now
          </button>
        </div>
      )}
      {canChange.value && (
        <label class="inline">
          <strong>When there’s a new version</strong>
          <Select value={rule} options={RULES} pick={pick} />
        </label>
      )}
      <div>
        <h3>How each version has run</h3>
        {runs.map((r, i) => {
          const from = r.from ?? now.value - 90 * DAY,
            n = outages(list, from, r.to);
          return (
            <div key={i} class="version">
              <div class="wide">
                <strong>{shortImage(r.image)}</strong>
                <span class="mute">
                  {r.from ? `From ${c.when(r.from, now.value)}` : i ? `Until ${c.when(r.to, now.value)}` : 'Since Chowkidar has known it'}
                </span>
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
                  canAct.value &&
                  i <= 3 &&
                  !u?.fixed && (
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
      <p class="mute small">
        An update keeps the old version until the new one passes 3 health checks. If it doesn’t, the old one goes back by itself.
      </p>
    </div>
  );
}
