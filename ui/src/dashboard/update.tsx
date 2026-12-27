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
  return since < WORSE && after > before + 1
    ? { last, text: `${after} problems since the update, compared with ${before} in the week before.` }
    : null;
}

export async function goBack(app: App, n: number, to: string): Promise<void> {
  if (
    await confirm({
      title: `Roll back to ${shortImage(to)}?`,
      text: `${app.name} restarts with its previous version. Its data isn’t rolled back.`,
      yes: 'Roll back',
      red: false,
    })
  ) {
    await attempt(() => api.updateBack(app.host, app.name, n), `Rolling back ${app.name}.`);
    lookSoon();
  }
}

const lookNow = () => attempt(api.look, 'Checking for updates.').then(lookSoon);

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
          {`Current version: ${runs}. `}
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
        tag: 'Updating',
        to: s.to,
        note: 'The previous version is kept until the new one is healthy.',
        far: `${s.passed} of ${s.of} checks`,
      };
    case 'queued':
      return { colour: 'blue', icon: Again, tag: 'Update queued', to: s.to, note: 'Updates are installed one at a time.' };
    case 'worse':
      return {
        colour: 'red',
        icon: Warn,
        tag: `More problems since the update from ${shortImage(s.last.from)}`,
        note: s.text,
        button: <Main press={() => goBack(app, 0, s.last.from)}>Roll back to {shortImage(s.last.from)}</Main>,
      };
    case 'undone':
      return {
        colour: 'red',
        icon: Undo,
        tag: 'Update rolled back',
        to: s.to,
        note: `${sentence(s.why || 'the update failed')} The previous version was restored.`,
        button: <Main press={() => (s.big ? review(app) : install(app, s.to))}>Try again</Main>,
      };
    case 'elsewhere':
      return {
        colour: 'grey',
        icon: Tools,
        tag: s.keeper ? `Managed by ${s.keeper}` : 'Managed outside Chowkidar',
        to: s.to,
        note: s.keeper ? `Change the version in ${s.keeper}.` : 'Chowkidar doesn’t have permission to update this app.',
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
          tag: 'Major update',
          to: s.to,
          note: `${s.database ? 'Database: its data is backed up first. ' : ''}Approval required.`,
          button: <Main press={() => review(app)}>Review</Main>,
        };
      return {
        colour: 'blue',
        icon: Up,
        tag: shortImage(s.to) === runs ? 'New build available' : 'Update available',
        to: s.to,
        note: `${found(u?.seen)}${s.database ? 'Database: its data is backed up first.' : 'Rolled back automatically if unhealthy.'}`,
        button: <Main press={() => install(app, s.to)}>Update</Main>,
      };
    case 'unknown':
      return {
        colour: 'grey',
        icon: Warn,
        tag: 'Update status unknown',
        note: `${s.why}.`,
        button: !s.login ? (
          <Look />
        ) : (
          canChange.value && (
            <a class="button main" {...link('/settings/registries/new')}>
              Add credentials
            </a>
          )
        ),
      };
    case 'latest':
      return {
        colour: 'green',
        icon: Tick,
        tag: 'Up to date',
        note: `Last checked ${ago(now.value - Date.parse(looked.value!))}. ${lastly(u?.past?.[0])}`,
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
    Check for updates
  </button>
);

/** Leads to what the makers of an app say is new, when that is known. */
function Notes({ app }: { app: App }): JSX.Element | null {
  const notes = releaseNotes(app.labels);
  return notes ? (
    <a class="button" href={notes} target="_blank" rel="noreferrer">
      Release notes
    </a>
  ) : null;
}

/** For the Versions tab: everything else that can be done about a new version. */
export function NewVersion({ app }: { app: App }): JSX.Element | null {
  const to = app.update?.new || app.update?.bigger;
  if (!to || !looked.value) return null;
  const skip = () => attempt(() => api.updateSkip(app.host, app.name), 'Version skipped.').then(lookSoon);
  return (
    <div class="new-version">
      <div class="grow">
        <strong>{shortImage(to)} is available</strong>
        <p class="mute small">Last checked {ago(now.value - Date.parse(looked.value))}</p>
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
      ? 'A database can’t always be rolled back after a major update. Its data is backed up first.'
      : 'Major updates can include breaking changes. Review the release notes first.';
  if (await confirm({ title: `Install ${shortImage(u.bigger)}?`, text, yes: 'Install', red: false })) await install(app, u.bigger, true);
}

async function anyway(app: App, to: string, keeper: string): Promise<void> {
  if (
    await confirm({
      title: `Install ${shortImage(to)} anyway?`,
      text: `${keeper} manages the version of ${app.name} and may revert this update.`,
      yes: 'Install',
      red: false,
    })
  )
    await install(app, to, true);
}

const sentence = (s: string) => `${s.charAt(0).toUpperCase()}${s.slice(1).replace(/\.$/, '')}.`;
/** Go writes the year 1 for a moment that isn't known. */
const found = (seen?: string) => (seen && Date.parse(seen) > 0 ? `Found ${ago(now.value - Date.parse(seen))}. ` : '');
const lastly = (last?: Change) =>
  last
    ? `${last.back ? 'Last update rolled back' : 'Last updated'} ${clock.value.when(Date.parse(last.at), now.value)}.`
    : 'No updates yet.';
