import { expect, it } from 'vitest';
import { cut } from './pager';

it('stays on a page that exists', () => {
  expect(cut(52, 10, 5)).toEqual({ from: 50, pages: 6, page: 5 });
  expect(cut(12, 10, 5)).toEqual({ from: 10, pages: 2, page: 1 });
  expect(cut(0, 10, 3)).toEqual({ from: 0, pages: 1, page: 0 });
  expect(cut(52, 0, 2)).toEqual({ from: 0, pages: 1, page: 0 });
});
