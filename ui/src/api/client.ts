// Talks to the server. Every answer that isn't good becomes a Refusal with sentences a
// person can read.

import type { Agent, Alert, Apps, Check, Entry, Hello, Host, Key, Registry, Saved, Settings, SpanRow, Trial } from './types';

export class Refusal extends Error {
  constructor(
    readonly code: number,
    readonly problems: string[],
  ) {
    super(problems.join(' '));
  }
}

/** Set by the app: what to do when the sign-in has run out. */
export const session = { lost: () => {} };

async function ask<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new Refusal(0, ['Chowkidar doesn’t answer. Is it running?']);
  }
  if (res.ok) return res.json() as Promise<T>;
  const say = ((await res.json().catch(() => null)) as { problems?: string[] } | null)?.problems;
  if (res.status === 401 && !path.endsWith('/sign-in')) session.lost();
  throw new Refusal(res.status, say ?? [`The server answered ${res.status}.`]);
}

const get = <T>(path: string) => ask<T>('GET', path);
const post = <T = { ok: boolean }>(path: string, body: unknown = {}) => ask<T>('POST', path, body);
const query = (o: Record<string, string | number>) => new URLSearchParams(Object.entries(o).map(([k, v]) => [k, String(v)])).toString();

export const api = {
  hello: () => get<Hello>('/api/hello'),
  signIn: (user: string, password: string, stay: boolean) =>
    post('/api/sign-in', { user, password, stay, zone: Intl.DateTimeFormat().resolvedOptions().timeZone }),
  signOut: () => post('/api/sign-out'),
  password: (now: string, next: string) => post('/api/password', { now, next }),

  makeKey: (name: string, may: Key['may']) => post<{ key: string }>('/api/keys', { name, may }),

  apps: () => get<Apps>('/api/apps'),
  uptime: (hours: number) => get<SpanRow[]>(`/api/uptime?${query({ hours })}`),
  history: (before = 0, limit = 5000) => get<Entry[]>(`/api/history?${query({ before, limit })}`),
  clearHistory: () => ask<{ ok: boolean }>('DELETE', '/api/history'),
  metrics: (host: string, app: string, hours: number) => get<[number, number, number][]>(`/api/metrics?${query({ host, app, hours })}`),
  alerts: () => get<Alert[]>('/api/alerts'),
  bell: (did: { gone?: string[]; read?: string[] }) => post<Alert[]>('/api/alerts', did),

  act: (host: string, app: string, action: string) => post('/api/act', { host, app, action }),
  pauseApp: (host: string, app: string, on: boolean) => post('/api/pause', { host, app, on }),
  pauseCheck: (check: string, on: boolean) => post('/api/pause', { check, on }),
  /** Pauses an agent until a moment, or resumes it. Answers with the bell. */
  pauseAgent: (agent: string, until: Date | null) => post<Alert[]>('/api/pause', { agent, until }),
  look: () => post('/api/look'),
  update: (host: string, app: string, image: string) => post('/api/update', { host, app, image }),
  updateBack: (host: string, app: string, back: number) => post('/api/update', { host, app, back }),
  updateSkip: (host: string, app: string) => post('/api/update', { host, app, skip: true }),

  settings: () => get<Saved>('/api/settings'),
  save: (settings: Settings, version: number) => ask<Saved>('PUT', '/api/settings', { settings, version }),

  tryCheck: (c: Check) => post<Trial>('/api/try/check', c),
  tryAgent: (a: Agent) => post<Trial>('/api/try/agent', a),
  tryHost: (h: Host) => post<Trial>('/api/try/host', h),
  tryRegistry: (r: Registry) => post<Trial>('/api/try/registry', r),
  tryScript: (host: string, app: string, script: string) => post<Trial>('/api/try/script', { host, app, script }),
};
