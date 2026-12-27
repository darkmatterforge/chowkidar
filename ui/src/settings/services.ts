// What each message service asks for. The names are those internal/send reads.

import type { Option } from '../parts/controls';

export interface ServiceField {
  name: string;
  label: string;
  hint?: string;
  placeholder?: string;
  secret?: boolean;
  yes?: boolean; // a switch
  long?: boolean;
  options?: Option[];
  when?: (d: Record<string, string>) => boolean;
}

export interface Service {
  name: string;
  about: string;
  badge: string; // two letters on its own colour, to know it by
  colour: string;
  edits: boolean; // it can change a message that was sent
  fields: ServiceField[];
}

const list = (o: [string, string][]): Option[] => o.map(([value, label]) => ({ value, label }));

const SOUNDS = list([
  ['', 'Pushover’s own'],
  ['pushover', 'Pushover'],
  ['bike', 'Bike'],
  ['bugle', 'Bugle'],
  ['cashregister', 'Cash register'],
  ['classical', 'Classical'],
  ['cosmic', 'Cosmic'],
  ['falling', 'Falling'],
  ['gamelan', 'Gamelan'],
  ['incoming', 'Incoming'],
  ['intermission', 'Intermission'],
  ['magic', 'Magic'],
  ['mechanical', 'Mechanical'],
  ['pianobar', 'Piano bar'],
  ['siren', 'Siren'],
  ['spacealarm', 'Space alarm'],
  ['tugboat', 'Tug boat'],
  ['alien', 'Alien alarm'],
  ['climb', 'Climb'],
  ['persistent', 'Persistent'],
  ['echo', 'Echo'],
  ['updown', 'Up down'],
  ['vibrate', 'Vibrate only'],
  ['none', 'Silent'],
]);

export const SERVICES: Record<string, Service> = {
  telegram: {
    name: 'Telegram',
    badge: 'TG',
    colour: '#1B7DB0',
    about: 'Bot messages to a chat',
    edits: true,
    fields: [
      { name: 'bottoken', label: 'Bot token', secret: true, hint: 'From @BotFather' },
      { name: 'chatid', label: 'Chat ID', placeholder: '-1001234', hint: 'Numeric chat ID, or @name of a channel' },
      { name: 'threadid', label: 'Thread ID', placeholder: 'Optional' },
      { name: 'silent', label: 'Send silently', yes: true },
      {
        name: 'buttons',
        label: 'Restart button in chat',
        hint: 'Available to everyone in the chat. Requires a bot that no other application uses',
        yes: true,
      },
    ],
  },
  discord: {
    name: 'Discord',
    badge: 'DC',
    colour: '#5865F2',
    about: 'Channel webhook',
    edits: true,
    fields: [{ name: 'webhookurl', label: 'Webhook URL', secret: true, hint: 'Channel settings, Integrations, Webhooks' }],
  },
  slack: {
    name: 'Slack',
    badge: 'SL',
    colour: '#4A154B',
    about: 'Incoming webhook',
    edits: false,
    fields: [
      { name: 'webhookurl', label: 'Webhook URL', secret: true },
      { name: 'channel', label: 'Channel', placeholder: '#general' },
      { name: 'username', label: 'Bot name', placeholder: 'Optional' },
      { name: 'iconemoji', label: 'Icon emoji', placeholder: ':robot_face:' },
    ],
  },
  mailto: {
    name: 'Email',
    badge: 'EM',
    colour: '#D23B2E',
    about: 'SMTP server',
    edits: false,
    fields: [
      { name: 'to', label: 'Recipients', placeholder: 'me@example.com', hint: 'Comma-separated' },
      { name: 'host', label: 'SMTP server', placeholder: 'smtp.example.com' },
      { name: 'username', label: 'Username' },
      { name: 'password', label: 'Password', secret: true },
      { name: 'from', label: 'From', placeholder: 'Chowkidar <alerts@example.com>' },
      { name: 'port', label: 'Port', placeholder: '587' },
      {
        name: 'tls',
        label: 'Encryption',
        options: list([
          ['', 'When the server offers it'],
          ['starttls', 'STARTTLS, always'],
          ['ssl', 'TLS from the start'],
        ]),
      },
      { name: 'ignoreTlsError', label: 'Skip certificate verification', hint: 'For testing only', yes: true },
      { name: 'cc', label: 'CC', placeholder: 'Optional' },
      { name: 'bcc', label: 'BCC', placeholder: 'Optional' },
      { name: 'customSubject', label: 'Subject', placeholder: 'Optional' },
      { name: 'dkimDomain', label: 'DKIM domain', placeholder: 'Optional', hint: 'Signs messages to improve delivery' },
      { name: 'dkimSelector', label: 'DKIM selector', placeholder: 'Optional' },
      { name: 'dkimKey', label: 'DKIM private key', secret: true, long: true },
      { name: 'dkimHeaderKeys', label: 'DKIM headers to sign', placeholder: 'Optional' },
      { name: 'dkimSkipHeaderKeys', label: 'DKIM headers to skip', placeholder: 'Optional' },
    ],
  },
  ntfy: {
    name: 'ntfy',
    badge: 'NT',
    colour: '#317E93',
    about: 'ntfy.sh or self-hosted',
    edits: false,
    fields: [
      { name: 'host', label: 'Server', placeholder: 'https://ntfy.sh' },
      { name: 'topic', label: 'Topic' },
      {
        name: 'authMethod',
        label: 'Authentication',
        options: list([
          ['', 'Nothing'],
          ['userpass', 'Username and password'],
          ['token', 'Access token'],
        ]),
      },
      { name: 'username', label: 'Username', when: (d) => d.authMethod === 'userpass' },
      { name: 'password', label: 'Password', secret: true, when: (d) => d.authMethod === 'userpass' },
      { name: 'token', label: 'Access token', secret: true, when: (d) => d.authMethod === 'token' },
      { name: 'priority', label: 'Priority', placeholder: '1 to 5' },
      { name: 'iconUrl', label: 'Icon URL', placeholder: 'Optional' },
    ],
  },
  pover: {
    name: 'Pushover',
    badge: 'PO',
    colour: '#2478C7',
    about: 'Push notifications',
    edits: false,
    fields: [
      { name: 'user', label: 'User key', secret: true },
      { name: 'token', label: 'App token', secret: true },
      { name: 'device', label: 'Device', placeholder: 'All devices' },
      { name: 'title', label: 'Title', placeholder: 'Optional' },
      {
        name: 'priority',
        label: 'Priority',
        options: list([
          ['', 'Normal'],
          ['-2', 'Lowest'],
          ['-1', 'Low'],
          ['1', 'High'],
          ['2', 'Emergency'],
        ]),
      },
      { name: 'sound', label: 'Sound', options: SOUNDS },
      { name: 'ttl', label: 'Emergency expiry in seconds', placeholder: '3600', when: (d) => d.priority === '2' },
    ],
  },
  gotify: {
    name: 'Gotify',
    badge: 'GO',
    colour: '#3A7D44',
    about: 'Self-hosted Gotify server',
    edits: false,
    fields: [
      { name: 'host', label: 'Server', placeholder: 'gotify.example.com' },
      { name: 'token', label: 'App token', secret: true, hint: 'Create an application in Gotify and copy its token' },
    ],
  },
  webhook: {
    name: 'Webhook',
    badge: 'WH',
    colour: '#5A6C80',
    about: 'JSON to any URL',
    edits: false,
    fields: [{ name: 'url', label: 'URL', secret: true, placeholder: 'https://hooks.example.com/chowkidar' }],
  },
};
