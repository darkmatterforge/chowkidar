// The search box: words, filters as small tags, and suggestions while typing.

import type { JSX } from 'preact';
import { useState } from 'preact/hooks';
import type { App } from '../api/types';
import { apps } from '../lib/live';
import { narrow, phone } from '../lib/screen';
import { plural } from '../lib/time';
import { kindOf, nameOf, stateWord, toneOf } from '../lib/words';
import { Select } from '../parts/controls';
import { Cross, Filter, Find } from '../parts/icons';
import { countFacets } from './pick';
import {
  by,
  clearFilters,
  facets,
  filtersOpen,
  flipToken,
  groupBy,
  openApp,
  opened,
  openFilters,
  scoped,
  shown,
  tokens,
  words,
} from './state';

export const GROUPS = [
  { value: 'app', label: 'Group' },
  { value: 'host', label: 'Host' },
  { value: 'type', label: 'Type' },
];

interface Suggestion {
  text: string;
  kind: string;
  note: string;
  tone: string;
  go: () => void;
}

function suggest(word: string): Suggestion[] {
  if (!word) return [];
  const byName: Suggestion[] = scoped.value
    .filter((a) => nameOf(a).toLowerCase().includes(word))
    .slice(0, 4)
    .map((a: App) => ({ text: nameOf(a), kind: kindOf(a).one, note: stateWord(a), tone: toneOf(a), go: () => openApp(a) }));
  const byFilter = countFacets(apps.value, tokens.value, facets.value, 200).flatMap((f) =>
    f.rows
      .filter((r) => r.count && !r.on && r.value.toLowerCase().includes(word))
      .map((r) => ({
        text: r.value,
        kind: `Filter by ${f.facet.toLowerCase()}`,
        note: plural(r.count, 'app'),
        tone: 'quiet',
        go: () => flipToken(f.facet, r.value),
      })),
  );
  return [...byName, ...byFilter.slice(0, 5)];
}

export function Search(): JSX.Element {
  const [open, setOpen] = useState(false),
    [at, setAt] = useState(-1);
  const word = words.value.trim().toLowerCase(),
    list = open ? suggest(word) : [];
  const take = (s: Suggestion) => {
    words.value = '';
    setOpen(false);
    setAt(-1);
    s.go();
  };
  const key = (e: KeyboardEvent) => {
    if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && list.length) {
      e.preventDefault();
      setAt((at + (e.key === 'ArrowDown' ? 1 : at < 0 ? 0 : -1) + list.length) % list.length);
    } else if (e.key === 'Enter') {
      if (list[at]) take(list[at]);
      else setOpen(false);
    } else if (e.key === 'Escape') {
      if (list.length) setOpen(false);
      else words.value = '';
    } else if (e.key === 'Backspace' && !words.value && tokens.value.length) {
      tokens.value = tokens.value.slice(0, -1);
    }
  };
  return (
    <div class="search">
      <div class="search-box">
        <Find />
        {tokens.value.map((t) => (
          <button
            key={t.facet + t.value}
            type="button"
            class="token"
            aria-label={`Remove ${t.facet} ${t.value}`}
            onClick={() => flipToken(t.facet, t.value)}
          >
            <span>{t.facet}</span>
            {t.value}
            <Cross size={10} />
          </button>
        ))}
        <input
          id="find"
          type="text"
          role="combobox"
          aria-label="Search and filter apps"
          aria-expanded={list.length > 0}
          aria-controls="suggestions"
          aria-activedescendant={at >= 0 ? `suggestion-${at}` : undefined}
          aria-autocomplete="list"
          autocomplete="off"
          spellcheck={false}
          placeholder={tokens.value.length ? '' : phone.value ? 'Search' : 'Search apps, hosts, types, labels'}
          value={words.value}
          onInput={(e) => {
            words.value = e.currentTarget.value;
            opened.value = {};
            setOpen(true);
            setAt(-1);
          }}
          onFocus={() => setOpen(true)}
          onBlur={() => setOpen(false)}
          onKeyDown={key}
        />
        {!words.value && !tokens.value.length && !narrow.value && <kbd aria-hidden="true">/</kbd>}
        <button
          type="button"
          class="filter-button"
          aria-label="Filters"
          aria-expanded={filtersOpen.value}
          onClick={() => openFilters(!filtersOpen.value)}
        >
          <Filter />
          <span class="desk">Filters</span>
          {tokens.value.length > 0 && <span class="count">{tokens.value.length}</span>}
        </button>
      </div>
      {list.length > 0 && (
        <div id="suggestions" role="listbox" aria-label="Suggestions" onMouseDown={(e) => e.preventDefault()}>
          {list.map((s, i) => (
            <div key={s.kind + s.text} id={`suggestion-${i}`} role="option" aria-selected={i === at} onClick={() => take(s)}>
              <Found text={s.text} word={word} />
              <span class={`note ${s.tone}`}>{s.note}</span>
              <span class="kind">{s.kind}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

/** The text with the part that was typed made to stand out. */
function Found(p: { text: string; word: string }): JSX.Element {
  const i = p.text.toLowerCase().indexOf(p.word);
  return (
    <span class="grow">
      {p.text.slice(0, i)}
      <mark>{p.text.slice(i, i + p.word.length)}</mark>
      {p.text.slice(i + p.word.length)}
    </span>
  );
}

/** Every filter to press. On a phone it slides up over the page. */
export function Filters(): JSX.Element | null {
  if (!filtersOpen.value) return null;
  return (
    <>
      <div class="shade phone-only" aria-hidden="true" onClick={() => openFilters(false)} />
      <div class="filters" role="group" aria-label="Filters">
        <div class="phone-only filters-head">
          <h2>Filters</h2>
          <button type="button" class="text-button" onClick={clearFilters}>
            Clear all
          </button>
          <button type="button" class="tool" aria-label="Close filters" title="Close" onClick={() => openFilters(false)}>
            <Cross />
          </button>
        </div>
        <label class="phone-only facet">
          <span>Group by</span>
          <Select value={by.value} options={GROUPS} pick={(v) => (groupBy.value = v)} />
        </label>
        {countFacets(apps.value, tokens.value, facets.value).map((f) => (
          <div key={f.facet} role="group" aria-label={f.facet} class="facet">
            <span>{f.facet}</span>
            <div>
              {f.rows.map((r) => (
                <button
                  key={r.value}
                  type="button"
                  aria-pressed={r.on}
                  class={r.count ? '' : 'zero'}
                  onClick={() => flipToken(f.facet, r.value)}
                >
                  {r.value} <span>{r.count}</span>
                </button>
              ))}
            </div>
          </div>
        ))}
        <div class="phone-only sticky">
          <button type="button" class="button main" onClick={() => openFilters(false)}>
            Show {plural(shown.value.length, 'app')}
          </button>
        </div>
      </div>
    </>
  );
}
