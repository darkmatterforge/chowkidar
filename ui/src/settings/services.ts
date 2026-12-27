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
    about: 'A bot that writes to a chat',
    edits: true,
    fields: [
      { name: 'bottoken', label: 'Bot token', secret: true, hint: 'From @BotFather' },
      { name: 'chatid', label: 'Chat', placeholder: '-1001234', hint: 'The number of the chat, or @name of a channel' },
      { name: 'threadid', label: 'Thread', placeholder: 'Optional' },
      { name: 'silent', label: 'Send silently', yes: true },
      {
        name: 'buttons',
        label: 'Restart right from the chat',
        hint: 'Anyone in the chat can press the button. Use a bot that nothing else listens to',
        yes: true,
      },
    ],
  },
  discord: {
    name: 'Discord',
    badge: 'DC',
    colour: '#5865F2',
    about: 'A channel’s webhook',
    edits: true,
    fields: [{ name: 'webhookurl', label: 'Webhook address', secret: true, hint: 'Channel settings, Integrations, Webhooks' }],
  },
  slack: {
    name: 'Slack',
    badge: 'SL',
    colour: '#4A154B',
    about: 'An incoming webhook',
    edits: false,
    fields: [
      { name: 'webhookurl', label: 'Webhook address', secret: true },
      { name: 'channel', label: 'Channel', placeholder: '#general' },
      { name: 'username', label: 'Bot name', placeholder: 'Optional' },
      { name: 'iconemoji', label: 'Icon emoji', placeholder: ':robot_face:' },
    ],
  },
  mailto: {
    name: 'Email',
    badge: 'EM',
    colour: '#D23B2E',
    about: 'Through your mail server',
    edits: false,
    fields: [
      { name: 'to', label: 'Send to', placeholder: 'me@example.com', hint: 'Separate several with commas' },
      { name: 'host', label: 'Mail server', placeholder: 'smtp.example.com' },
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
      { name: 'ignoreTlsError', label: 'Skip the certificate check', hint: 'Only for testing', yes: true },
      { name: 'cc', label: 'CC', placeholder: 'Optional' },
      { name: 'bcc', label: 'BCC', placeholder: 'Optional' },
      { name: 'customSubject', label: 'Subject', placeholder: 'Optional' },
      { name: 'dkimDomain', label: 'DKIM domain', placeholder: 'Optional', hint: 'Signs your mail so it isn’t marked as spam' },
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
    about: 'ntfy.sh, or your own',
    edits: false,
    fields: [
      { name: 'host', label: 'Server', placeholder: 'https://ntfy.sh' },
      { name: 'topic', label: 'Topic' },
      {
        name: 'authMethod',
        label: 'Sign in with',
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
      { name: 'iconUrl', label: 'Icon address', placeholder: 'Optional' },
    ],
  },
  pover: {
    name: 'Pushover',
    badge: 'PO',
    colour: '#2478C7',
    about: 'The Pushover app',
    edits: false,
    fields: [
      { name: 'user', label: 'User key', secret: true },
      { name: 'token', label: 'App token', secret: true },
      { name: 'device', label: 'Device', placeholder: 'Every device' },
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
      { name: 'ttl', label: 'Seconds an emergency lasts', placeholder: '3600', when: (d) => d.priority === '2' },
    ],
  },
  gotify: {
    name: 'Gotify',
    badge: 'GO',
    colour: '#3A7D44',
    about: 'Your own Gotify server',
    edits: false,
    fields: [
      { name: 'host', label: 'Server', placeholder: 'gotify.example.com' },
      { name: 'token', label: 'App token', secret: true, hint: 'Make an application in Gotify and copy its token' },
    ],
  },
  webhook: {
    name: 'Webhook',
    badge: 'WH',
    colour: '#5A6C80',
    about: 'JSON to any address',
    edits: false,
    fields: [{ name: 'url', label: 'Address', secret: true, placeholder: 'https://hooks.example.com/chowkidar' }],
  },
};
