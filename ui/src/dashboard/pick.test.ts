import { expect, it } from 'vitest';
import type { App } from '../api/types';
import { shortIn } from '../lib/words';
import { byTokens, byWords, countFacets, facetsOf, group } from './pick';

const app = (name: string, more: Partial<App> = {}): App => ({
  host: 'local',
  name,
  kind: '',
  group: 'Media',
  check: 'c1',
  state: 'healthy',
  result: 'good',
  why: '',
  held: '',
  alone: false,
  tries: 0,
  next: null,
  since: null,
  image: `${name}:1`,
  labels: null,
  facts: null,
  update: null,
  doing: null,
  address: '',
  keeper: '',
  cannot: null,
  ...more,
});
const facets = facetsOf({ host: (id) => ({ local: 'Tower' })[id] ?? id, check: () => 'Media stack', action: () => 'Restart it' });
const list = [
  app('plex'),
  app('sonarr', { state: 'failing', labels: { team: 'tv', 'org.opencontainers.image.title': 'x' } }),
  app('caddy', { host: 'edge', group: 'Network' }),
  app('spare', { check: '', state: '' }),
];
const names = (l: App[]) => l.map((a) => a.name);

it('widens within a filter and narrows across them', () => {
  expect(
    names(
      byTokens(
        list,
        [
          { facet: 'Host', value: 'Tower' },
          { facet: 'Host', value: 'edge' },
        ],
        facets,
      ),
    ),
  ).toHaveLength(4);
  expect(
    names(
      byTokens(
        list,
        [
          { facet: 'Host', value: 'edge' },
          { facet: 'Group', value: 'Media' },
        ],
        facets,
      ),
    ),
  ).toEqual([]);
});

it('searches everything that is known, word by word', () => {
  expect(names(byWords(list, 'tower media', facets))).toEqual(['plex', 'sonarr', 'spare']);
  expect(names(byWords(list, 'unhealthy', facets))).toEqual(['sonarr']);
  expect(names(byWords(list, 'team=tv', facets))).toEqual(['sonarr']);
});

it('counts what each value would leave', () => {
  const rows = countFacets(list, [{ facet: 'Group', value: 'Network' }], facets);
  expect(rows.find((r) => r.facet === 'Host')!.rows).toEqual([{ value: 'edge', count: 1, on: false }]);
  expect(rows.find((r) => r.facet === 'Group')!.rows.map((r) => [r.value, r.count, r.on])).toEqual([
    ['Network', 1, true],
    ['Media', 3, false],
  ]);
  expect(
    countFacets(list, [], facets)
      .find((r) => r.facet === 'Label')!
      .rows.map((r) => r.value),
  ).toEqual(['team=tv']);
});

it('drops the namespace only inside its own group', () => {
  expect(shortIn('media/plex', 'media')).toBe('plex');
  expect(shortIn('media/plex', 'Films')).toBe('media/plex');
  expect(shortIn('media', 'media')).toBe('media');
});

it('puts trouble first', () => {
  const g = group(
    list,
    (a) => a.group,
    ['Network', 'Media'],
    (a) => (a.state === 'failing' ? 10 : 0),
  );
  expect(g.map((x) => x.name)).toEqual(['Media', 'Network']);
  expect(names(g[0]!.apps)).toEqual(['sonarr', 'plex', 'spare']);
});
