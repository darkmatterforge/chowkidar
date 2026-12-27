import { expect, it } from 'vitest';
import { placeAt } from './drag';

it('drops a row in the gap nearest to the pointer', () => {
  const middles = [20, 60, 100];
  expect([0, 30, 70, 200].map((y) => placeAt(middles, y))).toEqual([0, 1, 2, 3]);
});
