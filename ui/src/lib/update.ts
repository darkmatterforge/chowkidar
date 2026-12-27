// What there is to say about the version of an app: one of a few situations, worked out
// apart from how the card shows it.

import type { App, Change } from '../api/types';

export type Situation =
  | { is: 'going'; to: string; passed: number; of: number }
  | { is: 'queued'; to: string }
  | { is: 'worse'; last: Change; text: string }
  | { is: 'undone'; to: string; why: string; big: boolean }
  | { is: 'elsewhere'; to: string; keeper: string; forced: boolean }
  | { is: 'ready'; to: string; big: boolean; database: boolean }
  | { is: 'unknown'; why: string; login: string }
  | { is: 'latest' };

/** worse is what the uptime says since the last update; looked, whether versions were ever looked up. */
export function situation(app: App, worse: { last: Change; text: string } | null, looked: boolean): Situation {
  const u = app.update;
  if (app.doing) return { is: 'going', ...app.doing };
  if (!u) return { is: 'unknown', why: looked ? 'Its image can’t be looked up' : 'It hasn’t been looked up yet', login: '' };
  if (u.approved) return { is: 'queued', to: u.approved };
  if (worse) return { is: 'worse', ...worse };
  const to = u.new || u.bigger,
    big = !u.new,
    last = u.past?.[0];
  if (to && (u.keeper || u.fixed)) return { is: 'elsewhere', to, keeper: u.keeper, forced: !!u.keeper && !u.fixed };
  if (to && last?.back && last.to === to) return { is: 'undone', to, why: last.why, big };
  if (to) return { is: 'ready', to, big, database: u.database };
  if (u.noLogin) return { is: 'unknown', why: `There’s no login for ${u.noLogin} yet`, login: u.noLogin };
  if (u.trouble) return { is: 'unknown', why: `The last look failed: ${u.trouble}`, login: '' };
  return looked ? { is: 'latest' } : { is: 'unknown', why: 'It hasn’t been looked up yet', login: '' };
}

/** Where the people who make an app say what is new, when its image tells where that is. */
export function releaseNotes(labels: Record<string, string> | null): string {
  const source = (labels?.['org.opencontainers.image.source'] || labels?.['org.opencontainers.image.url'] || '').replace(
    /(\.git)?\/*$/,
    '',
  );
  // the image says it, so nothing but a web page is opened
  if (!/^https:\/\/[^/]/.test(source)) return '';
  if (/^https:\/\/(github\.com|codeberg\.org)\/[^/]+\/[^/]+$/.test(source)) return `${source}/releases`;
  if (/^https:\/\/gitlab\.com\/[^/]+\/.+$/.test(source)) return `${source}/-/releases`;
  return source;
}
