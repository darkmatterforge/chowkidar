// What is happening now. One loop asks the server; every page reads these signals.

import { computed, signal } from '@preact/signals';
import { api } from '../api/client';
import type { Alert, App, Entry, Hello, Look, OpenWindow } from '../api/types';
import { happenings } from './activity';
import { Clock, DAY, fromSpan, HOUR } from './time';
import { merge, type Uptime } from './uptime';

const LONGEST = 90; // days of uptime and history to show
const SOON = 2000; // between looks while something is being done

export const hello = signal<Hello | null>(null);
/** Whether the person at the page may restart, pause and update. The server checks it too. */
export const canAct = computed(() => ['act', 'everything'].includes(hello.value?.me?.may ?? ''));
/** Whether they may change the settings as well. */
export const canChange = computed(() => hello.value?.me?.may === 'everything');
export const apps = signal<App[]>([]);
export const lost = signal<Record<string, boolean>>({});
export const looked = signal<string | null>(null);
export const openWindows = signal<OpenWindow[]>([]);
export const watchOnly = signal(false);
/** The server was updated while this page was open. */
export const outdated = signal(false);
/** Seconds until the first look, for someone who asked for a wait after starting up. */
export const waiting = signal(0);
export const trouble = signal<Record<string, string>>({});
/** Messages in the last day, by agent. */
export const sent = signal<Record<string, number>>({});
export const uptime = signal<Uptime>(new Map());
export const entries = signal<Entry[]>([]);
export const alerts = signal<Alert[]>([]);
export const hostNames = signal<Record<string, string>>({});
export const checkNames = signal<Record<string, string>>({});
export const look = signal<Look>({ graph: 'cards', theme: 'auto', period: '7d', groupBy: 'app', openHealthy: false, refreshEvery: '30s', zone: '', plain: false });
export const loaded = signal(false);
export const updated = signal(0); // when the last answer came
export const problem = signal(''); // why there is no answer
/** The moment everything on the page is drawn for. It moves with each answer. */
export const now = signal(Date.now());

export const clock = computed(() => new Clock(look.value.zone));
export const activity = computed(() => happenings(entries.value, (from, to) => clock.value.between(from, to)));

let timer = 0, running = false, quickUntil = 0;

/** Reads everything once more, right away. */
export async function refresh(): Promise<void> {
  if (running) return;
  running = true;
  clearTimeout(timer);
  try {
    const first = !loaded.value;
    const [a, spans, made, bell] = await Promise.all([api.apps(), api.uptime(first ? LONGEST * 24 : 1), api.history(0, first ? 5000 : 200), api.alerts()]);
    apps.value = a.apps;
    lost.value = a.lost;
    looked.value = a.looked;
    waiting.value = a.begins ? Math.max(0, Math.ceil((Date.parse(a.begins) - Date.parse(a.now)) / 1000)) : 0;
    openWindows.value = a.windows;
    watchOnly.value = a.watchOnly;
    outdated.value = !!hello.value && hello.value.version !== a.version;
    trouble.value = a.trouble;
    sent.value = a.sent;
    uptime.value = merge(uptime.value, spans);
    const known = new Set(made.map((e) => e.id));
    entries.value = [...made, ...entries.value.filter((e) => !known.has(e.id))];
    alerts.value = bell;
    now.value = updated.value = Date.now();
    problem.value = '';
    loaded.value = true;
  } catch (e) {
    problem.value = (e as Error).message;
  } finally {
    running = false;
    clearTimeout(timer);
    const busy = Date.now() < quickUntil || waiting.value > 0 || apps.value.some((x) => x.doing || x.state === 'fixing');
    if (watching) timer = window.setTimeout(refresh, busy ? SOON : Math.max(fromSpan(look.value.refreshEvery), SOON));
  }
}

/** After something was pressed: looks often for a little while. */
export function lookSoon(): void {
  quickUntil = Date.now() + 20_000;
  void refresh();
}

let watching = false;

/** Starts or stops asking. A page that nobody sees doesn't ask. */
export function watch(on: boolean): void {
  watching = on && !document.hidden;
  clearTimeout(timer);
  if (watching) void refresh();
}

/** Forgets everything, for the next person who signs in. */
export function forget(): void {
  watch(false);
  loaded.value = false;
  apps.value = [];
  entries.value = [];
  alerts.value = [];
  uptime.value = new Map();
}

export const hostName = (id: string) => (id === 'outside' ? 'Outside Docker' : (hostNames.value[id] ?? id));
export const oldest = () => now.value - LONGEST * DAY;
export const hours = (n: number) => n * HOUR;
