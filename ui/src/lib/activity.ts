// Turns the list of decisions into what a person wants to read: problems from start to
// end, updates, and pauses.

import type { Entry } from '../api/types';
import { brief } from './time';
import { keyOf } from './uptime';
import { shortImage } from './words';

export type Sort = 'problem' | 'update' | 'note';

export interface Happening {
  id: number;
  at: number;
  end: number | null; // null: still going
  host: string;
  app: string; // empty: the host itself
  sort: Sort;
  title: string;
  text: string;
  said: string; // what the fix scripts printed, one try after another
}

/** Each action when it is done, while it goes on, and by name. */
const ACTIONS: Record<string, [string, string, string]> = {
  restart: ['Restarted', 'Restarting it', 'Restart'],
  start: ['Started', 'Starting it', 'Start'],
  stop: ['Stopped', 'Stopping it', 'Stop'],
  script: ['Ran the script', 'Running the script', 'The script'],
};
const FAILED = 'the action failed: ';

const times = (n: number) => (n === 1 ? 'once' : n === 2 ? 'twice' : `${n} times`);

interface Open {
  happening: Happening;
  tries: number;
  action: string;
  asked: string; // who asked, when a person did
}

/** Reads entries of any order; gives the newest first. */
export function happenings(entries: readonly Entry[]): Happening[] {
  const out: Happening[] = [];
  const open = new Map<string, Open>();
  for (const e of [...entries].sort((a, b) => a.id - b.id)) {
    const key = keyOf(e.host, e.app), at = Date.parse(e.at), now = open.get(key);
    const add = (sort: Sort, title: string, text: string, going = false): Happening => {
      const h: Happening = { id: e.id, at, end: going ? null : at, host: e.host, app: e.app, sort, title, text, said: '' };
      out.push(h);
      return h;
    };
    const close = (text: string) => {
      if (!now) return;
      now.happening.end = at;
      now.happening.text = text;
      open.delete(key);
    };
    const last = out.length;
    switch (e.kind) {
      case 'failing':
        if (!now) open.set(key, { happening: add('problem', wrong(e.why), 'Looking into it', true), tries: 0, action: '', asked: '' });
        break;
      case 'fix': {
        const by = /^asked for by (.*)$/.exec(e.why)?.[1] ?? '';
        const it = now ?? { happening: add(by ? 'note' : 'problem', by ? `${done(e.action)} by ${by}` : wrong(e.why), '', true), tries: 0, action: '', asked: by };
        it.tries = e.try || it.tries + 1;
        it.action = e.action;
        it.happening.text = by ? 'Waiting until it is healthy' : `${ACTIONS[e.action]?.[1] ?? 'Fixing it'}, try ${it.tries}`;
        open.set(key, it);
        break;
      }
      case 'waiting':
        if (now?.asked && e.why.startsWith(FAILED)) now.happening.title = `${ACTIONS[now.action]?.[2] ?? 'That'} failed, asked for by ${now.asked}`;
        if (now) now.happening.text = now.asked ? capital(e.why.replace(FAILED, '')) : `${done(now.action)} ${times(Math.max(now.tries, 1))}, waiting to see if it helped`;
        // nobody follows an app without a check, so this is where it ends
        if (now?.asked && !e.check) close(now.happening.title.includes(' failed') ? now.happening.text : 'Done');
        break;
      case 'recovered':
        close(!now?.tries ? 'Came back by itself' : now.asked ? 'Healthy again' : `${done(now.action)}${now.tries === 1 ? ', recovered first time' : ` ${times(now.tries)}, recovered`}`);
        break;
      case 'gave-up':
        if (now) now.happening.text = `Needs you: ${e.why}`;
        else open.set(key, { happening: add('problem', wrong(e.why), 'Needs you', true), tries: 0, action: '', asked: '' });
        break;
      case 'stopped':
        if (now) close(e.why === 'removed' ? 'It was removed' : 'It was stopped');
        else add('note', e.why === 'removed' ? 'Removed' : 'Stopped', '');
        break;
      case 'cant-tell':
        if (!e.app) open.set(key, { happening: add('problem', 'Can’t be reached', e.why, true), tries: 0, action: '', asked: '' });
        break;
      case 'seen-again':
        if (!e.app) close('It answers again');
        break;
      case 'paused':
        add('note', 'Paused', capital(e.why));
        break;
      case 'resumed':
        add('note', 'Watched again', '');
        break;
      case 'updated': {
        const [from = '', to = ''] = e.why.split(' to ');
        add('update', `Updated from ${shortImage(from)} to ${shortImage(to)}`, 'Passed its health checks');
        break;
      }
      case 'went-back':
        add('update', 'An update was undone', capital(e.why));
        break;
    }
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
const done = (action: string) => ACTIONS[action]?.[0] ?? 'Fixed';
const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
