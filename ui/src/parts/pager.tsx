// Going through a long list a page at a time.

import type { JSX } from 'preact';
import { useState } from 'preact/hooks';
import { Select } from './controls';
import { Left, Right } from './icons';

const SIZES = [10, 25, 50];
const ALL = '0';

export interface Pages<T> {
  /** What is on the page, and where in the whole list it starts. */
  list: T[];
  from: number;
  /** Goes to the page an item is on. */
  show: (i: number) => void;
  pager: JSX.Element | null;
}

/** Cuts out one page: where it starts, and how many pages there are. A page that is gone becomes the last one. */
export function cut(total: number, size: number, page: number): { from: number; pages: number; page: number } {
  const pages = size ? Math.max(1, Math.ceil(total / size)) : 1,
    at = Math.min(Math.max(page, 0), pages - 1);
  return { from: at * size, pages, page: at };
}

export function usePages<T>(all: T[], what: string): Pages<T> {
  const [size, setSize] = useState(SIZES[0]!),
    [wanted, setPage] = useState(0);
  const { from, pages, page } = cut(all.length, size, wanted),
    list = size ? all.slice(from, from + size) : all;
  const sizes = [...SIZES.map((n) => ({ value: `${n}`, label: `${n} on a page` })), { value: ALL, label: 'All on one page' }];
  return {
    list,
    from,
    show: (i) => setPage(size ? Math.floor(i / size) : 0),
    pager:
      all.length <= SIZES[0]! ? null : (
        <nav class="pager" aria-label={`Pages of ${what}`}>
          <Select
            label="How many on a page"
            value={`${size}`}
            options={sizes}
            pick={(v) => {
              setSize(+v);
              setPage(0);
            }}
          />
          <span class="grow" />
          <span aria-live="polite">
            {from + 1} to {from + list.length} of {all.length}
          </span>
          <button type="button" class="tool" aria-label="Previous page" disabled={!page} onClick={() => setPage(page - 1)}>
            <Left />
          </button>
          <button type="button" class="tool" aria-label="Next page" disabled={page >= pages - 1} onClick={() => setPage(page + 1)}>
            <Right />
          </button>
        </nav>
      ),
  };
}
