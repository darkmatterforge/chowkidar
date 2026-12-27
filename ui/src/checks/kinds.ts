// Every kind of check: what it asks for, and what healthy can mean. The names of the
// rules are those internal/probe reads.

import type { Target } from '../api/types';
import { type Option, options } from '../parts/controls';

export interface Field {
  key: Exclude<keyof Target, 'expect' | 'skipVerify' | 'script'>;
  label: string;
  placeholder?: string;
  hint?: string;
  options?: Option[];
  wide?: boolean;
}

export interface Rule {
  key: string;
  label: string; // after "It's healthy when"
  value?: string; // what it starts with; without one the rule is only on or off
  on: boolean;
  /** Something else that must be typed with it. */
  ask?: { key: 'query'; label: string; placeholder: string };
}

export interface Kind {
  key: string;
  badge: [letters: string, colour: string];
  group: string;
  title: string;
  about: string;
  name: string; // an example
  fields: Field[];
  rules: Rule[];
  login?: boolean;
  what: (t: Target) => string; // "Every minute, look at …"
}

const TLS = options({ '': 'Use TLS if offered', require: 'Require TLS', off: 'None' });
const at = (t: Target) => t.address || 'it';
const database = (port: string, hint: string): Field[] => [
  { key: 'address', label: 'Address', placeholder: '192.0.2.10' },
  { key: 'port', label: 'Port', placeholder: port },
  { key: 'tls', label: 'Encryption', options: TLS, hint },
];
const fast = (value: string, on = true): Rule => ({ key: 'faster', label: 'It answers in less than', value, on });

export const CHECK_KINDS: Kind[] = [
  {
    key: '',
    badge: ['CO', '#2478C7'],
    group: 'Apps',
    title: 'Container',
    about: 'One, or every one that matches, on Docker or Kubernetes',
    name: 'Media stack',
    fields: [],
    rules: [],
    what: () => 'its containers',
  },
  {
    key: 'http',
    badge: ['WE', '#1F7F72'],
    group: 'Websites',
    title: 'Website or API',
    about: 'A page or an address, on Docker or not',
    name: 'myshop.example',
    login: true,
    fields: [
      { key: 'address', label: 'Address', placeholder: 'https://myshop.example/health', wide: true },
      { key: 'method', label: 'Method', options: options({ '': 'GET', POST: 'POST', HEAD: 'HEAD' }) },
    ],
    rules: [
      { key: 'status', label: 'The status code is', value: '200-299', on: true },
      fast('1500 ms'),
      { key: 'contains', label: 'The page contains', value: 'Sign in', on: false },
      { key: 'json', label: 'A JSON value matches', value: '$.status = ok', on: false },
      { key: 'cert', label: 'Its certificate is good for at least', value: '14 days', on: false },
    ],
    what: at,
  },
  {
    key: 'certificate',
    badge: ['CE', '#2F7D45'],
    group: 'Websites',
    title: 'Certificate',
    about: 'Warns you before it runs out',
    name: 'myshop certificate',
    fields: [{ key: 'address', label: 'Address', placeholder: 'myshop.example:443', wide: true }],
    rules: [
      { key: 'cert', label: 'It’s good for at least', value: '14 days', on: true },
      { key: 'name', label: 'The name matches', on: true },
    ],
    what: (t) => `the certificate of ${at(t)}`,
  },
  {
    key: 'domain',
    badge: ['DN', '#5A6C80'],
    group: 'Websites',
    title: 'Domain name',
    about: 'Warns you before it runs out',
    name: 'myshop.example name',
    fields: [
      {
        key: 'address',
        label: 'Domain',
        placeholder: 'myshop.example',
        hint: 'Asks its registry. A few endings, such as .nz and .de, don’t say',
        wide: true,
      },
    ],
    rules: [{ key: 'registered', label: 'It’s registered for at least', value: '30 days', on: true }],
    what: (t) => `how long ${at(t)} is registered`,
  },
  {
    key: 'postgres',
    badge: ['PG', '#336791'],
    group: 'Databases',
    title: 'PostgreSQL',
    about: 'Also standby lag and connections',
    name: 'orders',
    login: true,
    fields: [...database('5432', ''), { key: 'database', label: 'Database', placeholder: 'postgres' }],
    rules: [
      fast('200 ms'),
      { key: 'connections', label: 'Connections used stay below', value: '80%', on: true },
      { key: 'lag', label: 'The standby is behind by less than', value: '30 seconds', on: false },
      {
        key: 'query',
        label: 'My own query returns',
        value: '1',
        on: false,
        ask: { key: 'query', label: 'Query', placeholder: 'SELECT count(*) FROM jobs' },
      },
    ],
    what: at,
  },
  {
    key: 'mysql',
    badge: ['MY', '#A35A00'],
    group: 'Databases',
    title: 'MySQL or MariaDB',
    about: 'Also replica lag',
    name: 'reports',
    login: true,
    fields: [...database('3306', ''), { key: 'database', label: 'Database', placeholder: 'Optional' }],
    rules: [
      fast('200 ms'),
      { key: 'connections', label: 'Connections used stay below', value: '80%', on: true },
      { key: 'lag', label: 'The replica is behind by less than', value: '30 seconds', on: false },
      {
        key: 'query',
        label: 'My own query returns',
        value: '1',
        on: false,
        ask: { key: 'query', label: 'Query', placeholder: 'SELECT 1' },
      },
    ],
    what: at,
  },
  {
    key: 'redis',
    badge: ['RE', '#C0392B'],
    group: 'Databases',
    title: 'Redis',
    about: 'Also memory and evictions',
    name: 'cache',
    login: true,
    fields: database('6379', ''),
    rules: [
      fast('200 ms'),
      { key: 'memory', label: 'Memory used stays below', value: '80%', on: true },
      { key: 'evicted', label: 'Keys pushed out per minute stay below', value: '100', on: false },
    ],
    what: at,
  },
  {
    key: 'mongo',
    badge: ['MO', '#2F7D45'],
    group: 'Databases',
    title: 'MongoDB',
    about: 'Also the replica set',
    name: 'events',
    login: true,
    fields: database('27017', ''),
    rules: [fast('200 ms'), { key: 'primary', label: 'The replica set has a primary', on: false }],
    what: at,
  },
  {
    key: 'tcp',
    badge: ['TC', '#5A6C80'],
    group: 'Network',
    title: 'Open port',
    about: 'Any TCP service, such as SSH or mail',
    name: 'ssh on edge',
    fields: [
      { key: 'address', label: 'Address', placeholder: 'edge.example' },
      { key: 'port', label: 'Port', placeholder: '22' },
    ],
    rules: [{ ...fast('500 ms'), label: 'It connects in less than' }],
    what: (t) => `port ${t.port || '…'} on ${at(t)}`,
  },
  {
    key: 'ping',
    badge: ['PI', '#7A4FB5'],
    group: 'Network',
    title: 'Ping',
    about: 'Routers, printers, anything with an address',
    name: 'router',
    fields: [{ key: 'address', label: 'Address', placeholder: '192.0.2.1' }],
    rules: [
      { key: 'roundtrip', label: 'It answers in less than', value: '100 ms', on: true },
      { key: 'loss', label: 'Lost packets stay below', value: '20%', on: false },
    ],
    what: at,
  },
  {
    key: 'dns',
    badge: ['NS', '#2478C7'],
    group: 'Network',
    title: 'DNS record',
    about: 'A name still points where it should',
    name: 'example.com DNS',
    fields: [
      { key: 'address', label: 'Domain', placeholder: 'example.com' },
      { key: 'record', label: 'Record', options: options({ '': 'A', AAAA: 'AAAA', CNAME: 'CNAME', MX: 'MX', TXT: 'TXT' }) },
      { key: 'server', label: 'Ask', placeholder: '1.1.1.1', hint: 'Empty: the server’s own' },
    ],
    rules: [{ key: 'gives', label: 'It gives', value: '192.0.2.10', on: true }, fast('300 ms', false)],
    what: (t) => `the DNS record of ${at(t)}`,
  },
  {
    key: 'script',
    badge: ['SH', '#4A4F78'],
    group: 'Anything else',
    title: 'Your own script',
    about: 'Shell script: exit 0 is healthy',
    name: 'disk space',
    fields: [],
    rules: [
      { key: 'exit', label: 'It exits with', value: '0', on: true },
      { ...fast('20 seconds'), label: 'It finishes within' },
      { key: 'output', label: 'Its output contains', value: 'OK', on: false },
    ],
    what: () => 'what your script says',
  },
  {
    key: 'heartbeat',
    badge: ['HB', '#B8336A'],
    group: 'Anything else',
    title: 'Heartbeat',
    about: 'Backups and cron jobs report in',
    name: 'nightly backup',
    fields: [],
    rules: [
      { key: 'by', label: 'A signal arrives each day by', value: '04:00', on: true },
      { key: 'every', label: 'The last signal is no older than', value: '25 hours', on: false },
      { key: 'said', label: 'The job says it succeeded', on: true },
    ],
    what: () => 'the last signal of the job',
  },
];

export const kindBy = (key: string) => CHECK_KINDS.find((k) => k.key === key) ?? CHECK_KINDS[0]!;
/** A kind in the address: containers have no key of their own. */
export const slugOf = (k: Kind) => k.key || 'container';
export const kindOfSlug = (slug?: string) => CHECK_KINDS.find((k) => slugOf(k) === slug);
/** The rules a new check of this kind begins with. */
export const startRules = (k: Kind) => Object.fromEntries(k.rules.filter((r) => r.on).map((r) => [r.key, r.value ?? '']));

export const ACTIONS: Record<string, string> = {
  restart: 'Restart',
  start: 'Start',
  stop: 'Stop',
  script: 'Run a script',
  '': 'Only tell me',
};
export const ACTIONS_OUTSIDE: Record<string, string> = { '': 'Only tell me', restart: 'Restart a container', script: 'Run a script' };
