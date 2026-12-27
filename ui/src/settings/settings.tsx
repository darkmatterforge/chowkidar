// The settings: the list of pages at the side, the open page, and the bar that saves.

import { signal } from '@preact/signals';
import type { JSX } from 'preact';
import { useEffect, useState } from 'preact/hooks';
import type { Settings, Trial } from '../api/types';
import { CheckForm } from '../checks/form';
import { CheckList } from '../checks/list';
import { useLatest } from '../lib/latest';
import { canChange, clock, hello, now, problem } from '../lib/live';
import { go, link, parts, path } from '../lib/router';
import { narrow } from '../lib/screen';
import { change, dirty, draft, edit, problems, save, saved, saving, undo } from '../lib/settings';
import { attempt, confirm, say } from '../parts/controls';
import { Back, Cross, Plus } from '../parts/icons';
import { Groups } from './groups';
import { LISTS, type List } from './lists';
import { countOf, type Page, pages } from './pages';
import { Password } from './password';
import { Blocks, type Row, RowView, Tabs, useTab } from './rows';
import { Story } from './story';

const query = signal('');
const NEW = 'new';
// the two halves of the Notifications page
const AGENTS = 'Notification agents';
const WHEN = 'When to message';
// and those of Users
const USERS = 'Users';
const GROUPS = 'Groups';
const SIGN_ON = 'Single sign-on';
const TABS: Record<string, string[]> = { notifications: [AGENTS, WHEN], people: [USERS, GROUPS, SIGN_ON] };

export function SettingsPage(): JSX.Element {
  const [, slug, item] = (void path.value, parts());
  const page = pages().find((p) => p.slug === slug) ?? (narrow.value && canChange.value ? undefined : pages()[0]);
  useEffect(() => {
    window.scrollTo(0, 0);
  }, [slug, item]);
  useEffect(() => {
    const stay = (e: BeforeUnloadEvent) => dirty.value && e.preventDefault();
    window.addEventListener('beforeunload', stay);
    return () => window.removeEventListener('beforeunload', stay);
  }, []);
  if (!draft.value || !saved.value) return <main class="silent">{problem.value || 'Opening the settings…'}</main>;
  const words = query.value.trim().toLowerCase();
  const side = canChange.value && (!narrow.value || !page);
  return (
    <main class={side || narrow.value ? 'settings' : 'settings alone'}>
      {side ? <Nav at={words ? undefined : page} /> : <h1 class="unseen">Settings</h1>}
      {words ? <Results words={words} /> : page && <Section key={page.slug + (item ?? '')} page={page} item={item} />}
      <SaveBar />
      <Password />
    </main>
  );
}

function Nav({ at }: { at?: Page }): JSX.Element {
  return (
    <div class="nav">
      <h1>Settings</h1>
      <input
        class="field"
        type="search"
        aria-label="Search settings"
        placeholder="Search settings"
        value={query.value}
        onInput={(e) => (query.value = e.currentTarget.value)}
      />
      <nav aria-label="Settings sections">
        {pages()
          .filter((p) => !p.parent)
          .map((p) => {
            const to = link(`/settings/${p.slug}`),
              here = at && (at.parent ?? at.slug) === p.slug;
            return (
              <a
                key={p.slug}
                href={to.href}
                aria-current={here ? 'page' : undefined}
                onClick={(e) => {
                  query.value = '';
                  to.onClick(e);
                }}
              >
                <span>{p.title}</span>
                <span class="mute">{countOf(p.slug)}</span>
              </a>
            );
          })}
      </nav>
      <Version />
    </div>
  );
}

/** Which Chowkidar this is, and a card when there is a later one. */
function Version(): JSX.Element {
  const h = hello.value,
    v = (n = '') => (/^\d+\./.test(n) ? `v${n}` : n),
    newer = h?.newer;
  return (
    <div class="about">
      <p>
        <span class="mute">App version</span>
        <strong>{v(h?.version)}</strong>
      </p>
      {newer && (
        <a
          class="newer"
          href={`https://github.com/darkmatterforge/chowkidar/releases/tag/v${newer.version}`}
          target="_blank"
          rel="noreferrer"
        >
          <strong>Update available</strong>
          <span>{v(newer.version)}</span>
          <span class="mute">Released {clock.value.day(Date.parse(newer.at), now.value)}. See what’s new</span>
        </a>
      )}
    </div>
  );
}

function Section({ page, item }: { page: Page; item?: string }): JSX.Element {
  const s = draft.value!,
    tabs = TABS[page.slug] ?? [],
    [tab, openTab] = useTab(tabs);
  const shown = tab === GROUPS ? 'access' : page.slug, // the groups are a list of their own on that page
    list = tab === SIGN_ON ? undefined : LISTS[shown],
    base = `/settings/${shown}`,
    parent = pages().find((p) => p.slug === page.parent);
  const up = item ? base : parent ? `/settings/${parent.slug}` : '/settings',
    upName = item ? page.title : (parent?.title ?? 'Settings');
  const add = page.slug === 'checks' ? 'Add check' : list?.add;
  return (
    <section class="section" aria-label={page.title}>
      {canChange.value && (narrow.value || page.parent) && (
        <button type="button" class="go-back" onClick={() => go(up)}>
          <Back />
          {upName}
        </button>
      )}
      <div class="section-head">
        <div>
          <h2>{item === NEW ? add : page.title}</h2>
          {!item && page.intro && <p class="mute">{page.intro}</p>}
        </div>
        {add && !item && (
          <a class="button main" {...link(`${base}/${NEW}`)}>
            <Plus />
            {add}
          </a>
        )}
        {item && (
          <button type="button" class="tool" aria-label="Close" title="Close" onClick={() => go(base)}>
            <Cross />
          </button>
        )}
      </div>
      {page.slug === 'checks' ? (
        item ? (
          <CheckForm id={item === NEW ? undefined : item} />
        ) : (
          <CheckList />
        )
      ) : list && item ? (
        <Item list={list} id={item === NEW ? undefined : item} base={base} />
      ) : (
        <>
          <Tabs names={tabs} at={tab} open={openTab} />
          {list && tab !== WHEN && <Cards list={list} base={base} />}
          {page.slug === 'groups' && <Groups />}
          {page.blocks && (!tabs.length || tab === WHEN || tab === SIGN_ON) && <Blocks blocks={page.blocks(s)} />}
          {tab === WHEN && <Story level={s.messages.level} />}
        </>
      )}
    </section>
  );
}

function Cards({ list, base }: { list: List<{ id: string }>; base: string }): JSX.Element | null {
  const s = saved.value!.settings,
    items = list.of(s);
  if (!items.length) return <p class="panel nothing mute">{list.empty ?? 'None yet.'}</p>;
  return (
    <table class="panel list-table">
      <thead>
        <tr>
          {['Name', ...list.heads, 'Status'].map((h) => (
            <th key={h}>{h}</th>
          ))}
          <th>
            <span class="unseen">What you can do</span>
          </th>
        </tr>
      </thead>
      <tbody>
        {items.map((x) => (
          <CardRow key={x.id} list={list} item={x} base={base} s={s} />
        ))}
      </tbody>
    </table>
  );
}

/** Runs a test and turns the answer into one line. */
async function tryOut(list: List<{ id: string }>, item: { id: string }): Promise<{ ok: boolean; text: string }> {
  try {
    const t: Trial = await list.test!.run(item);
    return { ok: t.ok, text: t.ok ? list.test!.good(t) : t.why };
  } catch (e) {
    return { ok: false, text: (e as Error).message };
  }
}

function CardRow({ list, item, base, s }: { list: List<{ id: string }>; item: { id: string }; base: string; s: Settings }): JSX.Element {
  const [note, setNote] = useState<{ ok: boolean; text: string } | null>(null),
    [busy, setBusy] = useState(false);
  const c = list.card(item, s);
  const test = async () => {
    setBusy(true);
    setNote(await tryOut(list, item));
    setBusy(false);
  };
  const flip = () =>
    attempt(() =>
      change((x) =>
        list
          .of(x)
          .filter((y) => y.id === item.id)
          .forEach(list.flip!),
      ),
    );
  const more = list.more?.(item);
  return (
    <tr>
      <th scope="row">
        {c.title}
        {c.tag && <span class="tag">{c.tag}</span>}
      </th>
      {c.cells.map((x, i) => (
        <td key={list.heads[i]} data-head={list.heads[i]}>
          {x}
        </td>
      ))}
      <td data-head="Status">
        <span class={`status ${c.status.tone}`}>{c.status.text}</span>
        {more && (
          <button type="button" class="button small-button" onClick={more.press}>
            {more.label}
          </button>
        )}
        <span role="status" class={`tried note ${note?.ok ? 'good' : 'bad'}`}>
          {busy ? 'Trying…' : note?.text}
        </span>
      </td>
      <td class="acts">
        {list.test && (
          <button type="button" class="button" disabled={busy} onClick={test}>
            {list.test.label}
          </button>
        )}
        {list.flip && (
          <button type="button" class="button" onClick={flip}>
            {c.status.tone === 'good' ? 'Turn off' : 'Turn on'}
          </button>
        )}
        <a class="button" {...link(`${base}/${item.id}`)}>
          Edit
        </a>
        <button type="button" class="button red" onClick={() => removeFrom(list, item, s)}>
          Delete
        </button>
      </td>
    </tr>
  );
}

/** Asks, and then takes one thing out of a list. Says whether it is gone. */
async function removeFrom(list: List<{ id: string }>, item: { id: string }, s: Settings): Promise<boolean> {
  const name = list.card(item, s).title;
  if (!(await confirm({ title: `Remove ${name}?`, text: list.removeText(item), yes: 'Remove' }))) return false;
  return attempt(
    () =>
      change((x) =>
        list.put(
          x,
          list.of(x).filter((y) => y.id !== item.id),
        ),
      ),
    `${name} is removed.`,
  );
}

/** The form for one thing in a list. A new one is kept apart until it is added. */
function Item({ list, id, base }: { list: List<{ id: string }>; id?: string; base: string }): JSX.Element {
  const s = draft.value!;
  const form = useLatest(() => (id ? { id: '' } : list.fresh(s))),
    fresh = id ? null : form.now,
    [note, setNote] = useState<{ ok: boolean; text: string } | null>(null),
    [busy, setBusy] = useState(false),
    [wrong, setWrong] = useState('');
  const newest = () => (id ? list.of(draft.value!).find((x) => x.id === id) : form.get());
  const item = fresh ?? list.of(s).find((x) => x.id === id);
  if (!item) return <p class="mute">That isn’t here any more.</p>;
  const set = (f: (x: { id: string }) => void) => {
    setNote(null);
    if (id)
      edit((x) =>
        list
          .of(x)
          .filter((y) => y.id === id)
          .forEach(f),
      );
    else form.change(f);
  };
  const clean = (x: { id: string }) => {
    const { by: _, ...rest } = x as { id: string; by?: string };
    return rest;
  };
  const test = async () => {
    setBusy(true);
    setNote(await tryOut(list, newest()!));
    setBusy(false);
  };
  const add = async () => {
    try {
      await change((x) => list.put(x, [...list.of(x), clean(form.get())]));
      say('Added.');
      go(base);
    } catch (e) {
      setWrong((e as Error).message);
    }
  };
  const remove = async () => (await removeFrom(list, item, s)) && go(base);
  return (
    <div class="form">
      <Blocks blocks={list.form(item, set, s, !!fresh)} />
      {wrong && (
        <p role="alert" class="wrong">
          {wrong}
        </p>
      )}
      <div class="ends">
        {fresh && (
          <button type="button" class="button main" onClick={add}>
            {list.add}
          </button>
        )}
        {list.test && (
          <button type="button" class="button" disabled={busy} onClick={test}>
            {busy ? 'Trying…' : list.test.label}
          </button>
        )}
        {fresh && (
          <button type="button" class="button" onClick={() => go(base)}>
            Cancel
          </button>
        )}
        <span class="grow" role="status">
          {note && <span class={note.ok ? 'note good' : 'note bad'}>{note.text}</span>}
        </span>
        {!fresh && (
          <button type="button" class="button red" onClick={remove}>
            {list.remove}
          </button>
        )}
      </div>
    </div>
  );
}

/** Every setting whose name or explanation has the words, from every page. */
function Results({ words }: { words: string }): JSX.Element {
  const s = draft.value!,
    hits = pages().flatMap((p) => {
      const rows = (p.blocks?.(s) ?? [])
          .flatMap((b) => b.rows)
          .filter((r) => `${r.label} ${r.hint ?? ''} ${p.title}`.toLowerCase().includes(words)),
        named = `${p.title} ${p.intro}`.toLowerCase().includes(words);
      return rows.length || named ? [{ page: p, rows: rows as Row[] }] : [];
    });
  return (
    <section class="section" aria-label="Search results">
      <div class="section-head">
        <h2>Search results</h2>
      </div>
      {!hits.length && <p class="mute">No setting matches “{query.value}”. Try another word.</p>}
      {hits.map(({ page, rows }) => (
        <div key={page.slug} class="panel">
          <h3>
            <button
              type="button"
              class="text-button"
              onClick={() => {
                query.value = '';
                go(`/settings/${page.slug}`);
              }}
            >
              {page.title}
            </button>
          </h3>
          {rows.map((r) => (
            <RowView key={r.label} row={r} />
          ))}
        </div>
      ))}
    </section>
  );
}

/** Appears while something isn't saved yet. */
function SaveBar(): JSX.Element | null {
  if (!dirty.value) return null;
  return (
    <div class="save-bar" role="status">
      <div class="grow">
        <strong>Not saved yet</strong>
        {problems.value.map((p) => (
          <p key={p} class="wrong">
            {p}
          </p>
        ))}
      </div>
      <button type="button" class="button" onClick={undo}>
        Undo
      </button>
      <button type="button" class="button main" disabled={saving.value} onClick={async () => (await save()) && say('Saved')}>
        Save changes
      </button>
    </div>
  );
}
