// The line under an app's name: which version it runs, and the one thing to do about it.

import type { ComponentChildren, JSX } from 'preact';
import { api } from '../api/client';
import type { App, Change } from '../api/types';
import { canAct, canChange, clock, looked, lookSoon, now } from '../lib/live';
import { link } from '../lib/router';
import { ago, DAY } from '../lib/time';
import { releaseNotes, type Situation, situation } from '../lib/update';
import { outages } from '../lib/uptime';
import { shortImage } from '../lib/words';
import { attempt, confirm } from '../parts/controls';
import { Again, type Icon, Tick, Tools, Undo, Up, Warn } from '../parts/icons';
import type { Colour } from '../parts/picture';
import { install } from './list';
import { stretches } from './state';

const WORSE = 3 * DAY; // how long after an update to compare with before

/** Whether it has broken more since its last update than in the week before. */
function worse(app: App): { last: Change; text: string } | null {
  const last = app.update?.past?.[0];
  if (!last || last.back) return null;
  const at = Date.parse(last.at),
    list = stretches(app),
    since = now.value - at;
  const after = outages(list, at, now.value),
    before = outages(list, at - 7 * DAY, at);
  return since < WORSE && after > before + 1 ? { last, text: `${after} problems since then, against ${before} in the week before.` } : null;
}

export async function goBack(app: App, n: number, to: string): Promise<void> {
  if (
    await confirm({
      title: `Go back to ${shortImage(to)}?`,
      text: `${app.name} restarts with the version it had before. Newer data it has written stays as it is.`,
      yes: 'Go back',
      red: false,
    })
  ) {
    await attempt(() => api.updateBack(app.host, app.name, n), `${app.name} is going back.`);
    lookSoon();
  }
}

const lookNow = () => attempt(api.look, 'Looking for new versions.').then(lookSoon);

interface Line {
  colour: Colour;
  icon: Icon;
  tag: string;
  to?: string;
  note: string;
  button?: ComponentChildren;
  far?: string; // how far it is
}

export function UpdateLine({ app }: { app: App }): JSX.Element {
  const s = situation(app, worse(app), !!looked.value),
    c = line(app, s),
    runs = shortImage(app.image),
    to = c.to && shortImage(c.to);
  return (
    <section class={`update ${c.colour}`} aria-label="Version">
      <span class="picture" aria-hidden="true">
        <c.icon size={20} />
      </span>
      <div class="grow">
        <strong>
          {c.tag}
          {to && to !== runs && `: ${to}`}
        </strong>
        <p>
          {s.is === 'latest' ? `${runs}. ` : `You’re on ${runs}. `}
          {c.note}
        </p>
      </div>
      {c.far ? <strong class="update-far">{c.far}</strong> : canAct.value && c.button}
    </section>
  );
}

/** What the line says and offers in each situation. The rest is on the Versions tab. */
function line(app: App, s: Situation): Line {
  const u = app.update,
    runs = shortImage(app.image);
  switch (s.is) {
    case 'going':
      return {
        colour: 'blue',
        icon: Again,
        tag: 'Updating now',
        to: s.to,
        note: 'The old one is kept until the new one is healthy.',
        far: `${s.passed} of ${s.of} checks`,
      };
    case 'queued':
      return { colour: 'blue', icon: Again, tag: 'Waiting its turn', to: s.to, note: 'Updates go in one at a time.' };
    case 'worse':
      return {
        colour: 'red',
        icon: Warn,
        tag: `Worse since the update from ${shortImage(s.last.from)}`,
        note: s.text,
        button: <Main press={() => goBack(app, 0, s.last.from)}>Go back to {shortImage(s.last.from)}</Main>,
      };
    case 'undone':
      return {
        colour: 'red',
        icon: Undo,
        tag: 'Update undone',
        to: s.to,
        note: `${sentence(s.why || 'it didn’t work')} The old one is back.`,
        button: <Main press={() => (s.big ? review(app) : install(app, s.to))}>Try again</Main>,
      };
    case 'elsewhere':
      return {
        colour: 'grey',
        icon: Tools,
        tag: s.keeper ? `Update in ${s.keeper}` : 'Update it where it’s set up',
        to: s.to,
        note: s.keeper ? `${s.keeper} sets this version, so change it there.` : 'Chowkidar may not change this app.',
        button: s.forced ? (
          <button type="button" class="button" onClick={() => anyway(app, s.to, s.keeper)}>
            Install anyway
          </button>
        ) : (
          <Notes app={app} />
        ),
      };
    case 'ready':
      if (s.big)
        return {
          colour: 'amber',
          icon: Warn,
          tag: 'Big version',
          to: s.to,
          note: `${s.database ? 'A database: its data is copied first. ' : ''}It waits for you.`,
          button: <Main press={() => review(app)}>Review</Main>,
        };
      return {
        colour: 'blue',
        icon: Up,
        tag: shortImage(s.to) === runs ? 'Newer build ready' : 'Update ready',
        to: s.to,
        note: `${found(u?.seen)}${s.database ? 'A database: its data is copied first.' : 'Goes back by itself if it isn’t healthy.'}`,
        button: <Main press={() => install(app, s.to)}>Update</Main>,
      };
    case 'unknown':
      return {
        colour: 'grey',
        icon: Warn,
        tag: 'Can’t tell if it’s the latest',
        note: `${s.why}.`,
        button: !s.login ? (
          <Look />
        ) : (
          canChange.value && (
            <a class="button main" {...link('/settings/registries/new')}>
              Add a login
            </a>
          )
        ),
      };
    case 'latest':
      return {
        colour: 'green',
        icon: Tick,
        tag: 'Up to date',
        note: `Checked ${ago(now.value - Date.parse(looked.value!))}. ${lastly(u?.past?.[0])}`,
        button: <Look />,
      };
  }
}

const Main = (p: { press: () => void; children: ComponentChildren }) => (
  <button type="button" class="button main" onClick={p.press}>
    {p.children}
  </button>
);

const Look = () => (
  <button type="button" class="button" onClick={lookNow}>
    Look now
  </button>
);

/** Leads to what the makers of an app say is new, when that is known. */
function Notes({ app }: { app: App }): JSX.Element | null {
  const notes = releaseNotes(app.labels);
  return notes ? (
    <a class="button" href={notes} target="_blank" rel="noreferrer">
      What’s new
    </a>
  ) : null;
}

/** For the Versions tab: everything else that can be done about a new version. */
export function NewVersion({ app }: { app: App }): JSX.Element | null {
  const to = app.update?.new || app.update?.bigger;
  if (!to || !looked.value) return null;
  const skip = () => attempt(() => api.updateSkip(app.host, app.name), 'Skipped. You’ll hear about the next one.').then(lookSoon);
  return (
    <div class="new-version">
      <div class="grow">
        <strong>{shortImage(to)} is there</strong>
        <p class="mute small">Looked {ago(now.value - Date.parse(looked.value))}</p>
      </div>
      <Notes app={app} />
      {canAct.value && (
        <>
          <Look />
          <button type="button" class="button plain" aria-label={`Skip ${shortImage(to)}`} onClick={skip}>
            Skip
          </button>
        </>
      )}
    </div>
  );
}

async function review(app: App): Promise<void> {
  const u = app.update!,
    text = u.database
      ? 'A database can’t always go back once a big version has touched its data. A copy of the data is taken first.'
      : 'Big versions can change how things work. Read its release notes first.';
  if (await confirm({ title: `Install ${shortImage(u.bigger)}?`, text, yes: 'Install it', red: false })) await install(app, u.bigger, true);
}

async function anyway(app: App, to: string, keeper: string): Promise<void> {
  if (
    await confirm({
      title: `Install ${shortImage(to)} anyway?`,
      text: `${keeper} sets the version of ${app.name}, so it may put the old one back.`,
      yes: 'Install it',
      red: false,
    })
  )
    await install(app, to, true);
}

const sentence = (s: string) => `${s.charAt(0).toUpperCase()}${s.slice(1).replace(/\.$/, '')}.`;
/** Go writes the year 1 for a moment that isn't known. */
const found = (seen?: string) => (seen && Date.parse(seen) > 0 ? `Found ${ago(now.value - Date.parse(seen))}. ` : '');
const lastly = (last?: Change) =>
  last ? `${last.back ? 'An update was undone' : 'Last updated'} ${clock.value.when(Date.parse(last.at), now.value)}.` : 'No updates yet.';
