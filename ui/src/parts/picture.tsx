// The icon in front of anything that happened, and its colour.

import type { JSX } from 'preact';
import type { Alert } from '../api/types';
import type { Sight } from '../lib/activity';
import { Again, Bell, Halt, type Icon, Pause, Play, Pulse, Tick, Tools, Undo, Up, Warn } from './icons';

export type Colour = 'red' | 'green' | 'blue' | 'amber' | 'grey';

const PICTURES: Record<Sight | Alert['kind'], [Icon, Colour]> = {
  failing: [Pulse, 'red'],
  failed: [Warn, 'red'],
  recovered: [Again, 'green'],
  restarted: [Again, 'green'],
  started: [Play, 'green'],
  stopped: [Halt, 'grey'],
  updated: [Up, 'blue'],
  undone: [Undo, 'amber'],
  paused: [Pause, 'grey'],
  maintenance: [Tools, 'grey'],
  upcoming: [Tools, 'grey'],
  began: [Pause, 'blue'],
  ended: [Play, 'blue'],
  running: [Tick, 'green'],
  release: [Bell, 'amber'],
  trouble: [Warn, 'amber'],
};

/** The icon on a coloured tile, for the alerts. */
export function Picture({ of }: { of: Alert['kind'] }): JSX.Element {
  const [Drawn, colour] = PICTURES[of];
  return (
    <span class={`picture ${colour}`} aria-hidden="true">
      <Drawn />
    </span>
  );
}

/** The icon by itself in its colour, for a list of what happened. */
export function Sign({ of }: { of: Sight }): JSX.Element {
  const [Drawn, colour] = PICTURES[of];
  return (
    <span class={`sign ${colour}`} aria-hidden="true">
      <Drawn size={22} />
    </span>
  );
}
