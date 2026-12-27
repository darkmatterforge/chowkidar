// What each state and kind of check is called, and its colour.

import type { App } from '../api/types';
import { hostName } from './live';

export type Tone = 'good' | 'bad' | 'warn' | 'quiet';

export const OUTSIDE = 'outside';

/** Kinds of check: the group on the dashboard, and one of them. */
const KINDS: Record<string, { many: string; one: string }> = {
  '': { many: 'Containers', one: 'Container' },
  docker: { many: 'Hosts', one: 'Docker host' },
  kubernetes: { many: 'Hosts', one: 'Kubernetes cluster' },
  http: { many: 'Websites', one: 'Website' },
  certificate: { many: 'Certificates', one: 'Certificate' },
  domain: { many: 'Domain names', one: 'Domain name' },
  postgres: { many: 'Databases', one: 'PostgreSQL' },
  mysql: { many: 'Databases', one: 'MySQL or MariaDB' },
  redis: { many: 'Databases', one: 'Redis' },
  mongo: { many: 'Databases', one: 'MongoDB' },
  tcp: { many: 'Network', one: 'Open port' },
  ping: { many: 'Network', one: 'Ping' },
  dns: { many: 'Network', one: 'DNS record' },
  script: { many: 'Scripts and jobs', one: 'Script' },
  heartbeat: { many: 'Scripts and jobs', one: 'Heartbeat' },
};

export const kindOf = (app: App) => KINDS[app.kind] ?? { many: 'Other', one: app.kind };

/** A host is a row among the apps, and has no name there. */
export const isHost = (a: App) => a.kind === 'docker' || a.kind === 'kubernetes';
export const nameOf = (a: App) => a.name || hostName(a.host);
/** The same, where it may go on to a second line: after the namespace, not in a word. */
export const nameIn = (a: App) => nameOf(a).replace('/', '/\u200b');

/** A name inside its own group: without the namespace when the group is called that already. */
export const shortIn = (name: string, group: string) => (group && name.startsWith(`${group}/`) ? name.slice(group.length + 1) : name);

/** Down, or on its way back up. */
export const isBad = (a: App) => ['failing', 'fixing', 'settling', 'needs-you'].includes(a.state);
/** Worth a look, but not down. */
export const isWarning = (a: App) =>
  a.state === 'unknown' ||
  (a.state === 'healthy' && a.result === 'starting') ||
  (a.state === 'healthy' && a.result === 'bad') ||
  (!a.state && ['bad', 'restarting'].includes(a.result));
export const isFlagged = (a: App) => isBad(a) || isWarning(a);
/** Nobody is judging it now. */
export const isUnwatched = (a: App) => ['', 'paused', 'stopped'].includes(a.state);

/** One or two words for a list. */
export function stateWord(a: App): string {
  if (a.doing) return 'Updating';
  if (isHost(a) && a.state !== 'paused') return a.state === 'failing' ? 'Unreachable' : 'Reachable';
  switch (a.state) {
    case 'healthy':
      return a.result === 'starting' ? 'Starting' : a.result === 'bad' ? 'Warning' : 'Healthy';
    case 'failing':
      return a.why.startsWith('crashed') ? 'Crashed' : a.kind ? 'Down' : 'Unhealthy';
    case 'fixing':
      return 'Recovery in progress';
    case 'settling':
      return 'Recovering';
    case 'needs-you':
      return 'Action required';
    case 'paused':
      return 'Paused';
    case 'unknown':
      return 'Unknown';
    case 'stopped':
      return 'Stopped';
  }
  return isWarning(a) ? 'Unhealthy' : 'No check'; // nobody checks it, but its host complains
}

export function toneOf(a: App): Tone {
  if (isBad(a)) return 'bad';
  if (isWarning(a)) return 'warn';
  return isUnwatched(a) ? 'quiet' : 'good';
}

/** The tag of an image, or the last part of its name when it has none. */
export function shortImage(image: string): string {
  const name = image.slice(image.lastIndexOf('/') + 1),
    [base = '', tag] = name.split('@')[0]!.split(':');
  return tag ?? base;
}
