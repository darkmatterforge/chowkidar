// What someone picked on the dashboard, and everything worked out from it.

import { computed, signal } from '@preact/signals';
import type { App } from '../api/types';
import { apps, checkNames, clock, hostName, look, now, uptime } from '../lib/live';
import { appPath, go, parts, path } from '../lib/router';
import { holdPage, narrow, phone, remember } from '../lib/screen';
import { draft, saved } from '../lib/settings';
import { DAY } from '../lib/time';
import { DOWN, keyOf, PERIODS, Slots, type Stretch, spent } from '../lib/uptime';
import { isBad, isFlagged, OUTSIDE } from '../lib/words';
import { byTokens, byWords, facetsOf, STATES, type Token } from './pick';

const periodKey = signal<string | undefined>(remember<string>('period'));
/** The bar that is looked at, or null for now. */
export const slot = signal<number | null>(null);
export const state = signal('All');
export const words = signal('');
export const tokens = signal<Token[]>([]);
export const groupBy = signal<string | undefined>(undefined);
export const filtersOpen = signal(false);
export const opened = signal<Record<string, boolean>>({});

export const period = computed(() => PERIODS.find((p) => p.key === (periodKey.value ?? look.value.period)) ?? PERIODS[1]!);
export const slots = computed(() => new Slots(period.value, now.value));
export const back = computed(() => slot.value !== null);
export const by = computed(() => groupBy.value ?? look.value.groupBy);

export const stretches = (a: App): readonly Stretch[] => uptime.value.get(keyOf(a.host, a.name)) ?? [];

/** How long an app was down in the bar that is looked at. */
export function downThen(a: App): number {
  const i = slot.value;
  return i === null ? 0 : spent(stretches(a), DOWN, slots.value.from(i), slots.value.to(i));
}
export const hurt = (a: App) => (back.value ? downThen(a) > 0 : isBad(a));
export const flagged = (a: App) => (back.value ? downThen(a) > 0 : isFlagged(a));

const ACTION: Record<string, string> = {
  restart: 'Restart it',
  start: 'Start it',
  stop: 'Stop it',
  script: 'Run a script',
  '': 'Only tell me',
};
export const facets = computed(() =>
  facetsOf({
    host: hostName,
    check: (id) => checkNames.value[id] ?? id,
    action: (id) => ACTION[(saved.value?.settings.checks ?? []).find((c) => c.id === id)?.action ?? ''] ?? '',
  }),
);

export const states = computed(() =>
  back.value ? { All: STATES.All!, 'Went down': hurt, Healthy: (a: App) => !hurt(a), Updates: STATES.Updates! } : STATES,
);
export const activeState = computed(() =>
  state.value in states.value
    ? state.value
    : ['Went down', 'Failing'].includes(state.value)
      ? back.value
        ? 'Went down'
        : 'Failing'
      : 'All',
);

export const scoped = computed(() => byTokens(apps.value, tokens.value, facets.value));
export const found = computed(() => byWords(scoped.value, words.value, facets.value));
export const shown = computed(() => found.value.filter((states.value as Record<string, (a: App) => boolean>)[activeState.value]!));
export const narrowed = computed(() => !!words.value.trim() || tokens.value.length > 0 || activeState.value !== 'All');

export function clearFilters(): void {
  words.value = '';
  tokens.value = [];
  state.value = 'All';
  opened.value = {};
}

export function flipToken(facet: string, value: string): void {
  const on = tokens.value.some((t) => t.facet === facet && t.value === value);
  tokens.value = on ? tokens.value.filter((t) => t.facet !== facet || t.value !== value) : [...tokens.value, { facet, value }];
  opened.value = {};
}

/** Hosts that are picked, by the name they are shown under. */
export const pickedHosts = computed(() => tokens.value.filter((t) => t.facet === 'Host').map((t) => t.value));

/** The hosts with something on them, in the order of the settings, with everything else last. */
export const hosts = computed(() => {
  const used = new Set(apps.value.map((a) => a.host)),
    listed = (draft.value?.hosts ?? []).filter((h) => !h.off).map((h) => h.id);
  return [...new Set([...listed, ...used].filter((h) => h !== OUTSIDE)), ...(used.has(OUTSIDE) ? [OUTSIDE] : [])];
});

/** The app in the address bar, if one is open. */
export const picked = computed(() => {
  const [page, host, name] = (void path.value, parts());
  return page === 'apps' && host ? { host, name: name ?? '' } : null;
});
export const pickedApp = computed(
  () => picked.value && apps.value.find((a) => a.host === picked.value!.host && a.name === picked.value!.name),
);

export const tab = signal('Overview');
/** On a narrow screen an app, or all activity, slides over the list. */
export const sheet = computed(() => narrow.value && (!!picked.value || parts()[0] === 'activity'));

let from = '/';
export function openApp(a: { host: string; name: string }, at = narrow.value ? 'Overview' : tab.value): void {
  if (!picked.value) from = path.value;
  tab.value = at;
  go(appPath(a.host, a.name));
}
export const openActivity = () => go('/activity');
export const leaveTo = computed(() => (void path.value, picked.value && from === '/activity' && narrow.value ? '/activity' : '/'));
export const leave = () => go(leaveTo.value);
sheet.subscribe((on) => holdPage(on || (phone.value && filtersOpen.value)));

export function openFilters(on: boolean): void {
  filtersOpen.value = on;
  holdPage(on && phone.value);
}

/** The bar that is looked at, in words. */
export const slotWords = computed(() => {
  const i = slot.value;
  if (i === null) return 'Live';
  const start = slots.value.from(i),
    end = slots.value.to(i),
    c = clock.value;
  return slots.value.width >= DAY ? c.day(start, now.value) : `${c.when(start, now.value)} to ${c.time(end)}`;
});

export function lookBack(i: number | null): void {
  slot.value = i === null || i >= slots.value.count - 1 ? null : Math.max(0, i);
  opened.value = {};
}

export function pickPeriod(key: string): void {
  periodKey.value = remember('period', key);
  slot.value = null;
}
