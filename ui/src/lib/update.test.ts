import { describe, expect, it } from 'vitest';
import type { App, Change, UpdateInfo } from '../api/types';
import { releaseNotes, situation } from './update';

const none: UpdateInfo = {
  image: 'a:1',
  new: '',
  bigger: '',
  seen: '',
  trouble: '',
  noLogin: '',
  approved: '',
  past: null,
  keeper: '',
  database: false,
  fixed: false,
};
const app = (more: Partial<UpdateInfo> | null, doing: App['doing'] = null) =>
  ({ image: 'a:1', update: more && { ...none, ...more }, doing }) as App;
const past = (more: Partial<Change>): Change[] => [{ from: 'a:1', to: 'a:2', oldID: '', at: '', back: false, why: '', ...more }];

describe('the version of an app', () => {
  const is = (a: App) => situation(a, null, true);
  it('says what is going on before what could be done', () => {
    expect(is(app({ new: 'a:2' }, { to: 'a:2', passed: 1, of: 3 }))).toEqual({ is: 'going', to: 'a:2', passed: 1, of: 3 });
    expect(is(app({ new: 'a:2', approved: 'a:2' }))).toEqual({ is: 'queued', to: 'a:2' });
    expect(situation(app({ new: 'a:3' }), { last: past({})[0]!, text: 'x' }, true).is).toBe('worse');
  });
  it('names the tool that sets it', () => {
    expect(is(app({ new: 'a:2', keeper: 'Argo CD', fixed: true }))).toEqual({
      is: 'elsewhere',
      to: 'a:2',
      keeper: 'Argo CD',
      forced: false,
    });
    expect(is(app({ new: 'a:2', keeper: 'Flux' }))).toMatchObject({ keeper: 'Flux', forced: true });
  });
  it('remembers that this very version was undone, and no other', () => {
    expect(is(app({ new: 'a:2', past: past({ back: true, why: 'unhealthy' }) }))).toEqual({
      is: 'undone',
      to: 'a:2',
      why: 'unhealthy',
      big: false,
    });
    expect(is(app({ new: 'a:3', past: past({ back: true }) })).is).toBe('ready');
  });
  it('keeps a big version apart, and is honest when it doesn’t know', () => {
    expect(is(app({ bigger: 'a:9', database: true }))).toEqual({ is: 'ready', to: 'a:9', big: true, database: true });
    expect(is(app({ noLogin: 'ghcr.io' }))).toMatchObject({ is: 'unknown', login: 'ghcr.io' });
    expect(is(app({}))).toEqual({ is: 'latest' });
    expect(situation(app({}), null, false).is).toBe('unknown');
  });
});

it('opens only web pages for what is new', () => {
  const from = (source: string) => releaseNotes({ 'org.opencontainers.image.source': source });
  expect(from('https://github.com/a/b.git')).toBe('https://github.com/a/b/releases');
  expect(from('https://gitlab.com/a/b/c')).toBe('https://gitlab.com/a/b/c/-/releases');
  expect(from('https://plex.tv/')).toBe('https://plex.tv');
  expect([from('javascript:alert(1)'), from('http://a.b'), releaseNotes(null)]).toEqual(['', '', '']);
});
