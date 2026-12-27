// Turns the list of decisions into what a person wants to read: problems from start to
// end, updates, and pauses.

import type { Entry } from '../api/types';
import { brief } from './time';
import { keyOf } from './uptime';
import { shortImage } from './words';

export type Sort = 'problem' | 'update' | 'note';

/** What the picture in front of it shows. */
export type Sight =
  'failing' | 'failed' | 'recovered' | 'restarted' | 'started' | 'stopped' | 'updated' | 'undone' | 'paused' | 'maintenance';

export interface Happening {
  id: number;
  at: number;
  end: number | null; // null: still going
  host: string;
  app: string; // empty: the host itself
  sort: Sort;
  look: Sight;
  bad: boolean; // it needs attention, or did
  title: string;
  text: string;
  said: string; // what the fix scripts printed, one try after another
}

/** Each action when it is done, while it goes on, and by name. */
const ACTIONS: Record<string, [done: string, doing: string, name: string, look: Sight]> = {
  restart: ['Restarted', 'Restarting', 'Restart', 'restarted'],
  start: ['Started', 'Starting', 'Start', 'started'],
  stop: ['Stopped', 'Stopping', 'Stop', 'stopped'],
  script: ['Script run', 'Running script', 'Script', 'restarted'],
};
const FAILED = 'the action failed: ';

const times = (n: number) => (n === 1 ? 'once' : n === 2 ? 'twice' : `${n} times`);

interface Open {
  happening: Happening;
  tries: number;
  action: string;
  asked: string; // who asked, when a person did
}

/** Says from when to when, on the clock of whoever reads it. */
type Between = (from: number, to: number) => string;

/** Reads entries of any order; gives the newest first. */
export function happenings(entries: readonly Entry[], between: Between): Happening[] {
  const out: Happening[] = [];
  const open = new Map<string, Open>(),
    pauses = new Map<string, Happening>(),
    before = new Map<string, string>();
  for (const e of [...entries].sort((a, b) => a.id - b.id)) {
    const key = keyOf(e.host, e.app),
      at = Date.parse(e.at),
      now = open.get(key);
    const add = (sort: Sort, look: Sight, title: string, text: string, going = false): Happening => {
      const h: Happening = {
        id: e.id,
        at,
        end: going ? null : at,
        host: e.host,
        app: e.app,
        sort,
        look,
        bad: going,
        title,
        text,
        said: '',
      };
      out.push(h);
      return h;
    };
    const close = (text: string) => {
      if (!now) return;
      now.happening.end = at;
      now.happening.text = text;
      now.happening.bad = now.happening.look === 'failed';
      if (now.happening.look === 'failing') now.happening.look = 'recovered';
      open.delete(key);
    };
    const last = out.length;
    switch (e.kind) {
      case 'failing':
        if (!now)
          open.set(key, {
            happening: add('problem', 'failing', wrong(e.why), 'Under investigation', true),
            tries: 0,
            action: '',
            asked: '',
          });
        break;
      case 'fix': {
        const by = /^asked for by (.*)$/.exec(e.why)?.[1] ?? '';
        const it = now ?? {
          happening: add(
            by ? 'note' : 'problem',
            by ? (ACTIONS[e.action]?.[3] ?? 'restarted') : 'failing',
            by ? `${done(e.action)} by ${by}` : wrong(e.why),
            '',
            true,
          ),
          tries: 0,
          action: '',
          asked: by,
        };
        it.tries = e.try || it.tries + 1;
        it.action = e.action;
        it.happening.text = by ? 'Waiting for a healthy status' : `${ACTIONS[e.action]?.[1] ?? 'Recovering'}, attempt ${it.tries}`;
        open.set(key, it);
        break;
      }
      case 'waiting':
        if (now?.asked && e.why.startsWith(FAILED)) {
          now.happening.title = `${ACTIONS[now.action]?.[2] ?? 'Action'} failed, requested by ${now.asked}`;
          now.happening.look = 'failed';
        }
        if (now)
          now.happening.text = now.asked
            ? capital(e.why.replace(FAILED, ''))
            : `${done(now.action)} ${times(Math.max(now.tries, 1))}, waiting for a healthy status`;
        // nobody follows an app without a check, so this is where it ends
        if (now?.asked && !e.check) close(now.happening.look === 'failed' ? now.happening.text : 'Completed');
        break;
      case 'recovered':
        close(
          !now?.tries
            ? 'Recovered without action'
            : now.asked
              ? 'Healthy again'
              : `${done(now.action)}${now.tries === 1 ? ', recovered on the first attempt' : ` ${times(now.tries)}, recovered`}`,
        );
        break;
      case 'gave-up':
        if (now) now.happening.text = `Action required: ${e.why}`;
        else
          open.set(key, { happening: add('problem', 'failing', wrong(e.why), 'Action required', true), tries: 0, action: '', asked: '' });
        break;
      case 'stopped':
        if (now) close(e.why === 'removed' ? 'The app was removed' : 'The app was stopped');
        else if (e.why === 'removed') add('note', 'stopped', 'Removed', '');
        else if (before.get(key) !== 'stopped') add('note', 'stopped', 'Stopped', '');
        break;
      case 'cant-tell':
        if (!e.app) open.set(key, { happening: add('problem', 'failing', 'Unreachable', e.why, true), tries: 0, action: '', asked: '' });
        break;
      case 'seen-again':
        if (!e.app) close('Connection restored');
        break;
      case 'paused': {
        const [, window, check] = /^(?:maintenance: (.*)|paused with (.*))$/.exec(e.why) ?? [];
        pauses.set(
          key,
          add('note', window ? 'maintenance' : 'paused', window ? `Paused for ${window}` : check ? `Paused with ${check}` : 'Paused', ''),
        );
        break;
      }
      case 'resumed': {
        const pause = pauses.get(key);
        if (!pause) break;
        pause.end = at;
        pause.text = `${between(pause.at, at)}, monitoring resumed`;
        pauses.delete(key);
        break;
      }
      case 'updated': {
        const [from = '', to = ''] = e.why.split(' to ');
        add('update', 'updated', `Updated from ${shortImage(from)} to ${shortImage(to)}`, 'Health checks passed');
        break;
      }
      case 'went-back': {
        const [, image, why] = /^(\S+): (.*)$/s.exec(e.why) ?? ['', '', e.why];
        add('update', 'undone', image ? `Update to ${shortImage(image)} rolled back` : 'Update rolled back', capital(why ?? ''));
        break;
      }
    }
    if (e.kind !== 'paused' && e.kind !== 'resumed') before.set(key, e.kind);
    if (e.said) {
      const h = open.get(key)?.happening ?? out[last];
      if (h) h.said += (h.said && '\n\n') + e.said;
    }
  }
  for (const h of out) if (h.sort === 'problem' && h.end !== null && h.end > h.at) h.text += `, after ${brief(h.end - h.at)}`;
  return out.sort((a, b) => b.at - a.at || b.id - a.id);
}

/** What is wrong, as the start of a line. */
const wrong = (why: string) => (why === 'unhealthy' ? 'Health check failing' : capital(why));
const done = (action: string) => ACTIONS[action]?.[0] ?? 'Recovered';
const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
