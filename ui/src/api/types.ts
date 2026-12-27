// The shapes the server sends and takes. They mirror internal/web and internal/settings.

/** A length of time as Go writes it: 1m30s. */
export type Span = string;

export type State = '' | 'healthy' | 'failing' | 'fixing' | 'settling' | 'needs-you' | 'paused' | 'unknown' | 'stopped';
export type Result = '' | 'good' | 'bad' | 'starting' | 'restarting' | 'stopped' | 'cant-tell';

export interface Fact {
  name: string;
  value: string;
}

export interface Change {
  from: string;
  to: string;
  oldID: string;
  at: string;
  back: boolean;
  why: string;
}

export interface UpdateInfo {
  image: string;
  new: string;
  bigger: string;
  seen: string; // when the new one was first found
  trouble: string;
  noLogin: string;
  approved: string;
  past: Change[] | null;
  keeper: string; // the tool that would undo an update
  database: boolean; // its data may not survive going back
  fixed: boolean; // it can't be updated from here
}

export interface App {
  host: string;
  name: string;
  kind: string;
  group: string;
  check: string;
  state: State;
  result: Result;
  why: string;
  held: string;
  alone: boolean;
  tries: number;
  next: string | null;
  since: string | null;
  image: string;
  labels: Record<string, string> | null;
  facts: Fact[] | null;
  update: UpdateInfo | null;
  doing: { to: string; passed: number; of: number } | null; // the update under way
  address: string;
  keeper: string; // another tool that sets its version, such as Argo CD
  cannot: string[] | null; // actions its host doesn't allow
}

export interface Apps {
  apps: App[];
  lost: Record<string, boolean>;
  now: string;
  looked: string | null;
  begins: string | null;
  trouble: Record<string, string>;
  sent: Record<string, number>;
  windows: OpenWindow[];
  version: string; // of the server, which may be newer than this page
  watchOnly: boolean; // this copy does and sends nothing by itself
}

/** A maintenance window that is open now, and what it covers. */
export interface OpenWindow {
  id: string;
  name: string;
  all: boolean;
  hosts: string[] | null;
  checks: string[] | null;
}

/** host, app, since, until, mood: 0 not measured, 1 up, 2 down */
export type SpanRow = [string, string, number, number, number];

export interface Entry {
  id: number;
  at: string;
  host: string;
  app: string;
  check: string;
  kind: string;
  action: string;
  try: number;
  why: string;
  said: string;
}

export interface Alert {
  id: string;
  kind: 'upcoming' | 'began' | 'ended' | 'running' | 'release' | 'trouble' | 'failed' | 'paused';
  bad: boolean;
  title: string;
  text: string;
  at: string | null;
  host: string;
  app: string;
  read: boolean;
  page: string;
  agent: string;
  paused: boolean;
}

export interface Hello {
  version: string;
  newer: { version: string; at: string } | null; // a later release
  me: Me | null; // empty: nobody is signed in
  first: boolean;
  open: boolean;
  look: Look;
  sso: string; // what its button says; empty when it is off
}

export type May = 'look' | 'act' | 'everything';

/** Who looks at the page. */
export interface Me {
  id: string;
  name: string;
  may: May;
  password: boolean; // has one here, which can be changed
}

export interface Trial {
  ok: boolean;
  why: string;
  facts: Fact[] | null;
  output: string;
}

export interface Look {
  graph: 'cards' | 'table' | 'grid';
  theme: 'auto' | 'light' | 'dark';
  period: string;
  groupBy: 'app' | 'host' | 'type';
  openHealthy: boolean;
  refreshEvery: Span;
  zone: string;
  plain: boolean; // no picture behind the pages
}

export interface SSO {
  on: boolean;
  name: string;
  issuer: string;
  clientID: string;
  secret: string;
  scopes: string[] | null;
  claim: string; // where the server lists someone's groups; empty: groups
  newcomer: string; // the access group of new people; empty: they stay out
}

/** What the people in it may do. */
export interface AccessGroup {
  id: string;
  name: string;
  may: May;
  from: string[] | null; // groups of the sign-in server
}

export interface Person {
  id: string;
  name: string;
  group: string;
  off: boolean;
  made: string;
  password: string; // the mask when there is one, or a new one on its way out
  issuer: string; // empty: has never come in through a sign-in server
  linked: boolean; // the group follows the sign-in server
}

/** What lets a script or another app in. */
export interface Key {
  id: string;
  name: string;
  may: 'look' | 'act';
  made: string;
}

export interface AppID {
  host: string;
  name: string;
}

export interface Host {
  id: string;
  kind: '' | 'kubernetes'; // '' is Docker
  name: string;
  off: boolean;
  address: string;
  ca: string;
  cert: string;
  key: string;
  skipVerify: boolean;
  token: string;
  namespaces: string[] | null;
  handsOff: boolean;
  takeOver: boolean;
  lookEvery: Span;
  lookTimeout: Span;
  offlineAfter: Span;
  tell: string[] | null;
  downText: string;
  backText: string;
}

export interface Target {
  address: string;
  port: string;
  method: string;
  login: string;
  tls: string;
  skipVerify: boolean;
  database: string;
  query: string;
  record: string;
  server: string;
  script: string;
  expect: Record<string, string> | null;
}

export interface Check {
  id: string;
  name: string;
  kind: string;
  target: Target;
  off: boolean;
  paused: boolean;
  group: string;
  hosts: string[] | null;
  match: { names: string[] | null; label: string; env: string; rest: boolean };
  healthScript: string;
  memoryBelow: number; // percent; 0: any
  action: string;
  script: string;
  fixApp: AppID;
  tell: string[] | null;
  every: Span;
  badChecks: number;
  goodChecks: number;
  maxTries: number;
  giveUpAfter: Span;
  wait: Span;
  timeout: Span;
  forgetAfter: Span;
  stuckAfter: Span;
  startStopped: boolean;
}

export interface Login {
  id: string;
  name: string;
  user: string;
  password: string;
}

export interface Script {
  id: string;
  name: string;
  path: string;
  off: boolean;
}

export interface Agent {
  id: string;
  name: string;
  service: string;
  details: Record<string, string>;
  off: boolean;
  everyCheck: boolean;
  level: string;
  burstLimit: number;
  burstWindow: Span;
  dailyLimit: number;
  dropQuietly: boolean;
  pauseOnFull: boolean;
  pausedUntil: string | null;
  wording: Record<string, { title: string; text: string }> | null;
}

export interface Window {
  id: string;
  title: string;
  description?: string;
  active: boolean;
  jobIDs?: string[];
  everything?: boolean;
  dockerHostIDs?: string[];
  strategy: string;
  onStart?: string;
  single?: { start: string; end: string };
  cron?: { expression: string; durationMinutes: number };
  recurInterval?: { everyDays: number; timeOfDay: string; durationMinutes: number };
  recurWeekly?: { weekdays: number[]; timeOfDay: string; durationMinutes: number };
  recurMonthly?: { daysOfMonth: number[]; timeOfDay: string; durationMinutes: number };
  timezone?: string;
  effectiveFrom?: string | null;
  effectiveTo?: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface Registry {
  id: string;
  name: string;
  address: string;
  user: string;
  password: string;
  skipVerify: boolean;
}

export interface Settings {
  server: {
    webAddress: string;
    name: string;
    scheduleZone: string;
    startDelay: Span;
    sideBySide: number;
    webTimeout: Span;
    idleConns: number;
    idlePerHost: number;
    idleFor: Span;
  };
  look: Look;
  signIn: { off: boolean; groups: AccessGroup[] | null; people: Person[] | null; sso: SSO; keys: Key[] | null };
  hosts: Host[];
  checks: Check[] | null;
  newChecks: { every: Span; badChecks: number; goodChecks: number; maxTries: number; wait: Span; timeout: Span; forgetAfter: Span };
  groups: { by: string; order: string[] | null; placed: Record<string, string> | null };
  pausedApps: AppID[] | null;
  scripts: Script[] | null;
  logins: Login[] | null;
  agents: Agent[] | null;
  messages: {
    level: string;
    quiet: boolean;
    quietFrom: string;
    quietTo: string;
    summary: boolean;
    summaryAt: string;
    separate: boolean;
    waitFirst: Span;
    remindEvery: Span;
    sayStart: boolean;
    startTell: string[] | null;
  };
  windows: Window[] | null;
  registries: Registry[] | null;
  updates: {
    lookEvery: Span;
    do: string;
    install: string;
    at: string;
    day: number;
    cron: string;
    databases: boolean;
    major: boolean;
    sameTag: boolean;
    minAge: Span;
    keepBroken: boolean;
    keepOld: Span;
    apps: Record<string, string> | null;
  };
  data: { keepHistory: Span; logLevel: string; logToFile: boolean; keepLogs: Span };
}

export interface Saved {
  settings: Settings;
  version: number;
  beats: Record<string, string>;
  ssoBack: string; // what the sign-in server must be told
  kinds: string[];
}
