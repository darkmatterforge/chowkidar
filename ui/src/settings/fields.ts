// Small helpers for describing rows: lists of choices that several pages share.

import type { Settings } from '../api/types';
import { options, type Option } from '../parts/controls';
import { edit, HERE, saved } from '../lib/settings';
import { Clock } from '../lib/time';
import type { Row } from './rows';

/** Every time zone there is, with this browser's own on top. */
export const ZONES: Option[] = [...new Set([HERE, 'UTC', ...Intl.supportedValuesOf('timeZone')])].map((z) => ({ value: z, label: z.replaceAll('_', ' ') + (z === HERE ? ', where you are' : '') }));

/** The zone all schedules are in, wherever a time is set. */
export const zoneRow = (s: Settings): Row => {
  const zone = s.server.scheduleZone || 'UTC';
  return { kind: 'pick', label: 'Time zone', hint: `For every schedule. It’s ${new Clock(zone).time(Date.now())} there now`, value: zone, options: ZONES, set: (v) => edit((x) => (x.server.scheduleZone = v)) };
};

export const agentOptions = (s: Settings): Option[] => (s.agents ?? []).map((a) => ({ value: a.id, label: a.name || 'No name yet' }));

export const LEVELS = [
  { value: 'needed', title: 'Only when I’m needed', text: 'It couldn’t be fixed, a check with no fix fails, or a host goes offline.' },
  { value: 'problems', title: 'Every problem', text: 'Also what broke and was fixed by itself, in one message each.' },
  { value: 'everything', title: 'Everything', text: 'Also each restart as it happens.' },
];

export const WEEKDAYS = options({ 0: 'Sunday', 1: 'Monday', 2: 'Tuesday', 3: 'Wednesday', 4: 'Thursday', 5: 'Friday', 6: 'Saturday' });

/** What a secret box shows: the mask counts as filled in. */
export const PLACE_SECRET = 'Kept encrypted';

/** Whether an item is saved already, or only on the page. */
export const isSaved = (list: { id: string }[] | null | undefined, id: string) => !!list?.some((x) => x.id === id);
export const savedSettings = () => saved.value!.settings;
