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
  more?: boolean;
  when?: (d: Record<string, string>) => boolean;
}

export interface Service {
  name: string;
  about: string;
  edits: boolean; // it can change a message that was sent
  fields: ServiceField[];
}

const list = (o: [string, string][]): Option[] => o.map(([value, label]) => ({ value, label }));

const SOUNDS = list([['', 'Pushover’s own'], ['pushover', 'Pushover'], ['bike', 'Bike'], ['bugle', 'Bugle'], ['cashregister', 'Cash register'], ['classical', 'Classical'], ['cosmic', 'Cosmic'], ['falling', 'Falling'], ['gamelan', 'Gamelan'], ['incoming', 'Incoming'], ['intermission', 'Intermission'], ['magic', 'Magic'], ['mechanical', 'Mechanical'], ['pianobar', 'Piano bar'], ['siren', 'Siren'], ['spacealarm', 'Space alarm'], ['tugboat', 'Tug boat'], ['alien', 'Alien alarm'], ['climb', 'Climb'], ['persistent', 'Persistent'], ['echo', 'Echo'], ['updown', 'Up down'], ['vibrate', 'Vibrate only'], ['none', 'Silent']]);

export const SERVICES: Record<string, Service> = {
  telegram: {
    name: 'Telegram',
    about: 'A bot that writes to a chat',
    edits: true,
    fields: [
      { name: 'bottoken', label: 'Bot token', secret: true, hint: 'From @BotFather' },
      { name: 'chatid', label: 'Chat', placeholder: '-1001234', hint: 'The number of the chat, or @name of a channel' },
      { name: 'threadid', label: 'Thread', placeholder: 'Optional', more: true },
      { name: 'silent', label: 'Send silently', yes: true, more: true },
    ],
  },
  discord: { name: 'Discord', about: 'A channel’s webhook', edits: true, fields: [{ name: 'webhookurl', label: 'Webhook address', secret: true, hint: 'Channel settings, Integrations, Webhooks' }] },
  slack: {
    name: 'Slack',
    about: 'An incoming webhook',
    edits: false,
    fields: [
      { name: 'webhookurl', label: 'Webhook address', secret: true },
      { name: 'channel', label: 'Channel', placeholder: '#general', more: true },
      { name: 'username', label: 'Bot name', placeholder: 'Optional', more: true },
      { name: 'iconemoji', label: 'Icon emoji', placeholder: ':robot_face:', more: true },
    ],
  },
  mailto: {
    name: 'Email',
    about: 'Through your mail server',
    edits: false,
    fields: [
      { name: 'to', label: 'Send to', placeholder: 'me@example.com', hint: 'Separate several with commas' },
      { name: 'host', label: 'Mail server', placeholder: 'smtp.example.com' },
      { name: 'username', label: 'Username' },
      { name: 'password', label: 'Password', secret: true },
      { name: 'from', label: 'From', placeholder: 'Chowkidar <alerts@example.com>', more: true },
      { name: 'port', label: 'Port', placeholder: '587', more: true },
      { name: 'tls', label: 'Encryption', options: list([['', 'When the server offers it'], ['starttls', 'STARTTLS, always'], ['ssl', 'TLS from the start']]), more: true },
      { name: 'ignoreTlsError', label: 'Skip the certificate check', hint: 'Only for testing', yes: true, more: true },
      { name: 'cc', label: 'CC', placeholder: 'Optional', more: true },
      { name: 'bcc', label: 'BCC', placeholder: 'Optional', more: true },
      { name: 'customSubject', label: 'Subject', placeholder: 'Optional', more: true },
      { name: 'dkimDomain', label: 'DKIM domain', placeholder: 'Optional', hint: 'Signs your mail so it isn’t marked as spam', more: true },
      { name: 'dkimSelector', label: 'DKIM selector', placeholder: 'Optional', more: true },
      { name: 'dkimKey', label: 'DKIM private key', secret: true, long: true, more: true },
      { name: 'dkimHeaderKeys', label: 'DKIM headers to sign', placeholder: 'Optional', more: true },
      { name: 'dkimSkipHeaderKeys', label: 'DKIM headers to skip', placeholder: 'Optional', more: true },
    ],
  },
  ntfy: {
    name: 'ntfy',
    about: 'ntfy.sh, or your own',
    edits: false,
    fields: [
      { name: 'host', label: 'Server', placeholder: 'https://ntfy.sh' },
      { name: 'topic', label: 'Topic' },
      { name: 'authMethod', label: 'Sign in with', options: list([['', 'Nothing'], ['userpass', 'Username and password'], ['token', 'Access token']]) },
      { name: 'username', label: 'Username', when: (d) => d.authMethod === 'userpass' },
      { name: 'password', label: 'Password', secret: true, when: (d) => d.authMethod === 'userpass' },
      { name: 'token', label: 'Access token', secret: true, when: (d) => d.authMethod === 'token' },
      { name: 'priority', label: 'Priority', placeholder: '1 to 5', more: true },
      { name: 'iconUrl', label: 'Icon address', placeholder: 'Optional', more: true },
    ],
  },
  pover: {
    name: 'Pushover',
    about: 'The Pushover app',
    edits: false,
    fields: [
      { name: 'user', label: 'User key', secret: true },
      { name: 'token', label: 'App token', secret: true },
      { name: 'device', label: 'Device', placeholder: 'Every device', more: true },
      { name: 'title', label: 'Title', placeholder: 'Optional', more: true },
      { name: 'priority', label: 'Priority', options: list([['', 'Normal'], ['-2', 'Lowest'], ['-1', 'Low'], ['1', 'High'], ['2', 'Emergency']]), more: true },
      { name: 'sound', label: 'Sound', options: SOUNDS, more: true },
      { name: 'ttl', label: 'Seconds an emergency lasts', placeholder: '3600', more: true, when: (d) => d.priority === '2' },
    ],
  },
  gotify: {
    name: 'Gotify',
    about: 'Your own Gotify server',
    edits: false,
    fields: [
      { name: 'host', label: 'Server', placeholder: 'gotify.example.com' },
      { name: 'token', label: 'App token', secret: true, hint: 'Make an application in Gotify and copy its token' },
    ],
  },
  webhook: { name: 'Webhook', about: 'JSON to any address', edits: false, fields: [{ name: 'url', label: 'Address', secret: true, placeholder: 'https://hooks.example.com/chowkidar' }] },
};
