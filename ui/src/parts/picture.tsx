// The coloured tile with an icon in front of anything that happened.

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

export function Picture({ of }: { of: Sight | Alert['kind'] }): JSX.Element {
  const [Drawn, colour] = PICTURES[of];
  return (
    <span class={`picture ${colour}`} aria-hidden="true">
      <Drawn />
    </span>
  );
}
