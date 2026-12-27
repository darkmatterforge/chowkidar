// Small helpers for describing rows: lists of choices that several pages share.

import type { Settings } from '../api/types';
import { edit, HERE, saved } from '../lib/settings';
import { Clock } from '../lib/time';
import { type Option, options } from '../parts/controls';
import type { Row } from './rows';

/** Every time zone there is, with this browser's own on top. */
export const ZONES: Option[] = [...new Set([HERE, 'UTC', ...Intl.supportedValuesOf('timeZone')])].map((z) => ({
  value: z,
  label: z.replaceAll('_', ' ') + (z === HERE ? ' (local)' : ''),
}));

/** The zone all schedules are in, wherever a time is set. */
export const zoneRow = (s: Settings): Row => {
  const zone = s.server.scheduleZone || 'UTC';
  return {
    kind: 'pick',
    label: 'Time zone',
    hint: `Used by all schedules. Current time: ${new Clock(zone).time(Date.now())}`,
    value: zone,
    options: ZONES,
    set: (v) => edit((x) => (x.server.scheduleZone = v)),
  };
};

export const agentOptions = (s: Settings): Option[] => (s.agents ?? []).map((a) => ({ value: a.id, label: a.name || 'Unnamed' }));

export const LEVELS = [
  { value: 'needed', title: 'Action required only', text: 'Recovery failed, a notify-only check failed, or a host went offline.' },
  { value: 'problems', title: 'All problems', text: 'Also problems that were resolved automatically, in one message each.' },
  { value: 'everything', title: 'All activity', text: 'Also every recovery attempt as it happens.' },
];

export const WEEKDAYS = options({ 0: 'Sunday', 1: 'Monday', 2: 'Tuesday', 3: 'Wednesday', 4: 'Thursday', 5: 'Friday', 6: 'Saturday' });

/** What a secret box shows: the mask counts as filled in. */
export const PLACE_SECRET = 'Stored encrypted';

export const savedSettings = () => saved.value!.settings;
