// The settings: what is saved, what is being changed, and saving it.

import { computed, signal } from '@preact/signals';
import { api } from '../api/client';
import type { Saved, Settings } from '../api/types';
import { canChange, checkNames, hostNames, look } from './live';
import { wantedTheme } from './screen';

/** The time zone of this browser. */
export const HERE = Intl.DateTimeFormat().resolvedOptions().timeZone;

export const saved = signal<Saved | null>(null);
/** The settings as they are being changed on the page. */
export const draft = signal<Settings | null>(null);
export const problems = signal<string[]>([]);
export const saving = signal(false);

export const dirty = computed(() => !!saved.value && !!draft.value && JSON.stringify(saved.value.settings) !== JSON.stringify(draft.value));

function take(s: Saved, keepDraft: boolean): void {
  saved.value = s;
  if (!keepDraft) draft.value = structuredClone(s.settings);
  look.value = s.settings.look;
  wantedTheme.value = s.settings.look.theme;
  hostNames.value = Object.fromEntries(s.settings.hosts.map((h) => [h.id, h.name]));
  checkNames.value = Object.fromEntries((s.settings.checks ?? []).map((c) => [c.id, c.name]));
}

/** Reads the saved settings. Changes that are not saved yet stay. */
export async function loadSettings(): Promise<void> {
  const keep = dirty.value;
  take(await api.settings(), keep);
  // schedules follow the clock of the first person who looks, until a zone is chosen
  if (canChange.value && !saved.value!.settings.server.scheduleZone)
    await change((s) => (s.server.scheduleZone = HERE)).catch(() => undefined);
}

/** Changes the draft. The change gets its own copy, so nothing else sees half of it. */
export function edit(change: (s: Settings) => void): void {
  if (!draft.value) return;
  const next = structuredClone(draft.value);
  change(next);
  draft.value = next;
}

export function undo(): void {
  draft.value = saved.value && structuredClone(saved.value.settings);
  problems.value = [];
}

/** Saves the draft. Says whether that worked; if not, problems says why. */
export async function save(): Promise<boolean> {
  if (!draft.value || !saved.value) return false;
  saving.value = true;
  try {
    take(await api.save(draft.value, saved.value.version), false);
    problems.value = [];
    return true;
  } catch (e) {
    problems.value = (e as { problems?: string[] }).problems ?? [(e as Error).message];
    return false;
  } finally {
    saving.value = false;
  }
}

/**
 * Makes one change and saves it at once, for a button that isn't part of a form. Other
 * changes on the page that are not saved yet stay as they are.
 */
export async function change(f: (s: Settings) => void): Promise<void> {
  if (!saved.value) return;
  const next = structuredClone(saved.value.settings),
    waiting = dirty.value;
  f(next);
  const answer = await api.save(next, saved.value.version);
  if (waiting) edit(f);
  take(answer, waiting);
}

/** A short ID that nothing else has. */
export const newID = () => crypto.getRandomValues(new Uint32Array(2)).reduce((s, n) => s + n.toString(36), '');

export const hostOf = (id: string) => saved.value?.settings.hosts.find((h) => h.id === id);
/** On Kubernetes an app has copies, and its name starts with its namespace. */
export const onCluster = (a: { host: string }) => hostOf(a.host)?.kind === 'kubernetes';
