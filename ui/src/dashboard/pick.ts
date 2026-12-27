// Which apps the list shows: by state, by filter, by words. Pure, so it is tested.

import type { App } from '../api/types';
import { isBad, isFlagged, isUnwatched, isWarning, kindOf, nameOf, stateWord } from '../lib/words';

export interface Token {
  facet: string;
  value: string;
}

/** What the names of hosts and checks are, and what a check does on failure. */
export interface Names {
  host: (id: string) => string;
  check: (id: string) => string;
  action: (id: string) => string;
}

export type Facets = Record<string, (a: App) => string[]>;

const NOISE =
  /^(org\.opencontainers|org\.label-schema|maintainer|build|com\.docker\.compose\.(config|container|depends|image|oneoff|version|project\.(config|working))|desktop\.docker)/;

/** What the search can filter by: each has a name, and the values one app has for it. */
export const facetsOf = (n: Names): Facets => ({
  Host: (a) => [n.host(a.host)],
  Type: (a) => [kindOf(a).many],
  Namespace: (a) => (!a.kind && a.name.includes('/') ? [a.name.split('/')[0]!] : []),
  Group: (a) => (a.group ? [a.group] : []),
  Check: (a) => (a.check ? [n.check(a.check)] : []),
  'On failure': (a) => (a.check ? [n.action(a.check)] : []),
  Label: (a) => Object.entries(a.labels ?? {}).flatMap(([k, v]) => (NOISE.test(k) ? [] : [`${k}=${v}`])),
});

/** The states along the top. When looking back, only what went down then is known. */
export const STATES: Record<string, (a: App) => boolean> = {
  All: () => true,
  Failing: isBad,
  Warning: isWarning,
  Healthy: (a) => !isUnwatched(a) && !isFlagged(a),
  'Not checked': isUnwatched,
  Updates: (a) => !!a.update?.new || !!a.update?.bigger,
};

const has = (tokens: Token[], facets: Facets, a: App, facet: string) =>
  tokens.some((t) => t.facet === facet && facets[facet]!(a).includes(t.value));

/** Values of one filter widen it; different filters narrow it. */
export function byTokens(apps: App[], tokens: Token[], facets: Facets, except = ''): App[] {
  const used = [...new Set(tokens.map((t) => t.facet))].filter((f) => f !== except && facets[f]);
  return apps.filter((a) => used.every((f) => has(tokens, facets, a, f)));
}

/** Every word must be somewhere in what is known about the app. */
export function byWords(apps: App[], text: string, facets: Facets): App[] {
  const words = text.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return apps;
  return apps.filter((a) => {
    const all = [nameOf(a), a.image, a.address, stateWord(a), ...Object.values(facets).flatMap((f) => f(a))].join(' ').toLowerCase();
    return words.every((w) => all.includes(w));
  });
}

export interface FacetRow {
  value: string;
  count: number;
  on: boolean;
}

/** Every filter with its values, and how many apps each would leave. */
export function countFacets(apps: App[], tokens: Token[], facets: Facets, most = 24): { facet: string; rows: FacetRow[] }[] {
  return Object.keys(facets).flatMap((facet) => {
    const base = byTokens(apps, tokens, facets, facet),
      count = new Map<string, number>();
    for (const a of base) for (const v of new Set(facets[facet]!(a))) count.set(v, (count.get(v) ?? 0) + 1);
    for (const t of tokens) if (t.facet === facet && !count.has(t.value)) count.set(t.value, 0);
    const rows = [...count].map(([value, n]) => ({ value, count: n, on: tokens.some((t) => t.facet === facet && t.value === value) }));
    rows.sort((a, b) => Number(b.on) - Number(a.on) || b.count - a.count || a.value.localeCompare(b.value));
    return rows.length ? [{ facet, rows: rows.slice(0, most) }] : [];
  });
}

export interface Group {
  name: string;
  apps: App[];
}

/** Groups with trouble come first, and so do the apps in trouble within each. */
export function group(apps: App[], by: (a: App) => string, order: string[], bad: (a: App) => number): Group[] {
  const groups = new Map<string, App[]>();
  for (const a of apps) groups.set(by(a), [...(groups.get(by(a)) ?? []), a]);
  const place = (name: string) => (order.includes(name) ? order.indexOf(name) : order.length);
  const weight = (list: App[]) => list.reduce((s, a) => s + bad(a), 0);
  return [...groups]
    .map(([name, list]) => ({ name, apps: list.sort((a, b) => bad(b) - bad(a) || nameOf(a).localeCompare(nameOf(b))) }))
    .sort((a, b) => weight(b.apps) - weight(a.apps) || place(a.name) - place(b.name) || a.name.localeCompare(b.name));
}
