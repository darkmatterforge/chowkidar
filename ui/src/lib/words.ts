// What each state and kind of check is called, and its colour.

import type { App } from '../api/types';

export type Tone = 'good' | 'bad' | 'warn' | 'quiet';

export const OUTSIDE = 'outside';

/** Kinds of check: the group on the dashboard, and one of them. */
export const KINDS: Record<string, { many: string; one: string }> = {
  '': { many: 'Containers', one: 'Container' },
  http: { many: 'Websites', one: 'Website' },
  certificate: { many: 'Certificates', one: 'Certificate' },
  postgres: { many: 'Databases', one: 'PostgreSQL' },
  mysql: { many: 'Databases', one: 'MySQL or MariaDB' },
  redis: { many: 'Databases', one: 'Redis' },
  mongo: { many: 'Databases', one: 'MongoDB' },
  tcp: { many: 'Network', one: 'Open port' },
  ping: { many: 'Network', one: 'Ping' },
  dns: { many: 'Network', one: 'DNS record' },
  script: { many: 'Your scripts', one: 'Script' },
  heartbeat: { many: 'Your scripts', one: 'Heartbeat' },
};

export const kindOf = (app: App) => KINDS[app.kind] ?? { many: 'Other', one: app.kind };

/** Down, or on its way back up. */
export const isBad = (a: App) => ['failing', 'fixing', 'settling', 'needs-you'].includes(a.state);
/** Worth a look, but not down. */
export const isWarning = (a: App) => a.state === 'unknown' || (a.state === 'healthy' && a.result === 'starting') || (a.state === 'healthy' && a.result === 'bad');
export const isFlagged = (a: App) => isBad(a) || isWarning(a);
/** Nobody is judging it now. */
export const isUnwatched = (a: App) => ['', 'paused', 'stopped'].includes(a.state);

/** One or two words for a list. */
export function stateWord(a: App): string {
  if (a.doing) return 'Updating';
  switch (a.state) {
    case 'healthy':
      return a.result === 'starting' ? 'Starting' : a.result === 'bad' ? 'Shaky' : 'Healthy';
    case 'failing':
      return a.why.startsWith('crashed') ? 'Crashed' : a.kind ? 'Down' : 'Unhealthy';
    case 'fixing':
      return 'Being fixed';
    case 'settling':
      return 'Recovering';
    case 'needs-you':
      return 'Needs you';
    case 'paused':
      return 'Paused';
    case 'unknown':
      return 'Can’t tell';
    case 'stopped':
      return 'Stopped';
  }
  return 'No check';
}

export function toneOf(a: App): Tone {
  if (isBad(a)) return 'bad';
  if (isWarning(a)) return 'warn';
  return isUnwatched(a) ? 'quiet' : 'good';
}

/** The tag of an image, or the last part of its name when it has none. */
export function shortImage(image: string): string {
  const name = image.slice(image.lastIndexOf('/') + 1), [base = '', tag] = name.split('@')[0]!.split(':');
  return tag ?? base;
}
