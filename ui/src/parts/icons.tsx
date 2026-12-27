// Every icon, drawn once.

import type { JSX } from 'preact';

type Props = { size?: number; class?: string };
export type Icon = (p: Props) => JSX.Element;

const line = (size: number, d: string, width = 1.9, box = 24) =>
  function Icon(p: Props): JSX.Element {
    const s = p.size ?? size;
    return (
      <svg
        class={p.class}
        width={s}
        height={s}
        viewBox={`0 0 ${box} ${box}`}
        fill="none"
        stroke="currentColor"
        stroke-width={width}
        stroke-linecap="round"
        stroke-linejoin="round"
        aria-hidden="true"
      >
        <path d={d} />
      </svg>
    );
  };

/** A filled shape in a 16 by 16 box, for the buttons that act on an app. */
const solid = (d: string) =>
  function Icon(p: Props): JSX.Element {
    const s = p.size ?? 14;
    return (
      <svg class={p.class} width={s} height={s} viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
        <path d={d} />
      </svg>
    );
  };

export const Play = solid('M3.5 1.8v12.4a.8.8 0 0 0 1.2.7l9.6-6.2a.8.8 0 0 0 0-1.4L4.7 1.1a.8.8 0 0 0-1.2.7z');
export const Halt = solid('M3.5 2h9A1.5 1.5 0 0 1 14 3.5v9a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 12.5v-9A1.5 1.5 0 0 1 3.5 2z');
export const Pause = solid(
  'M3.5 2h2a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1h-2a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1zM10.5 2h2a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1h-2a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1z',
);

export const Grip = solid('M5 2h2v2H5zM9 2h2v2H9zM5 7h2v2H5zM9 7h2v2H9zM5 12h2v2H5zM9 12h2v2H9z');
export const Bell = line(19, 'M18 9a6 6 0 1 0-12 0c0 6-2 7-2 7h16s-2-1-2-7M10 20a2 2 0 0 0 4 0');
export const Someone = line(19, 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8M4 20.5c.8-4 4-6 8-6s7.2 2 8 6');
export const Leave = line(19, 'M14 4H5v16h9M10 12h11M18 9l3 3-3 3');
export const Again = line(17, 'M20 12a8 8 0 1 1-2.6-5.9M20 3v5h-5', 2.2);
export const Cross = line(13, 'M2 2l10 10M12 2L2 12', 2, 14);
export const Tools = line(
  17,
  'M14.5 6.5a4 4 0 0 1 5-3.8l-2.6 2.6 1.8 1.8L21.3 4.5a4 4 0 0 1-5.3 5L7 18.5a1.8 1.8 0 0 1-2.5-2.5L13.5 7M4 4l5 5M14 14l6 6',
);
export const Tick = line(17, 'M5 12.5l4.5 4.5L19 7.5', 2.8);
export const Warn = line(17, 'M12 4L2.8 20h18.4zM12 10v4.5M12 17.3v.1', 2.2);
export const Plus = line(16, 'M12 5v14M5 12h14', 2.6);
export const Pulse = line(17, 'M3 12h4l2.5-6 4 12 2.5-6h5', 2.3);
export const Up = line(17, 'M12 19V5M6 11l6-6 6 6', 2.6);
export const Undo = line(17, 'M9 7L4 12l5 5M4 12h10a6 6 0 0 1 6 6', 2.4);
export const Back = line(20, 'M13 3l-7 7 7 7', 2.4, 20);
export const Left = line(18, 'M12.5 4l-6 6 6 6', 2.4, 20);
export const Right = line(18, 'M7.5 4l6 6-6 6', 2.4, 20);
export const Turn = line(10, 'M3 1l4 4-4 4', 1.8, 10);
export const Find = line(18, 'M14 8.5a5.5 5.5 0 1 1-11 0a5.5 5.5 0 1 1 11 0M13 13l5 5', 2, 20);
export const Filter = line(16, 'M0 3h16M3 8h10M6 13h4', 2, 16);

export function Theme(): JSX.Element {
  return (
    <svg width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" aria-hidden="true">
      <circle cx="12" cy="12" r="8.5" />
      <path d="M12 3.5v17a8.5 8.5 0 0 0 0-17z" fill="currentColor" />
    </svg>
  );
}

/** A cogwheel: teeth between two circles. */
const cog = (() => {
  const teeth = 8,
    points: string[] = [];
  for (let i = 0; i < teeth; i++)
    for (const [turn, r] of [
      [-0.3, 7.1],
      [-0.19, 9.6],
      [0.19, 9.6],
      [0.3, 7.1],
    ] as const) {
      const a = (2 * Math.PI * (i + turn)) / teeth;
      points.push(`${(12 + r * Math.sin(a)).toFixed(2)} ${(12 - r * Math.cos(a)).toFixed(2)}`);
    }
  return `M${points.join('L')}z`;
})();

export function Cog(): JSX.Element {
  return (
    <svg
      width="20"
      height="20"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      stroke-width="1.9"
      stroke-linejoin="round"
      aria-hidden="true"
    >
      <circle cx="12" cy="12" r="3.2" />
      <path d={cog} />
    </svg>
  );
}

/** The mark: a watchman. */
export function Mark({ size = 34 }: Props): JSX.Element {
  return (
    <svg width={(size * 94) / 108} height={size} viewBox="22 12 94 108" aria-hidden="true">
      <path
        d="M91 38c1,3 1,5 1,8 0,13 -10,23 -23,23 -14,0 -24,-10 -24,-23 0,-3 0,-5 1,-8l-7 -14 30 -8 28 8 -6 14 0 0zm-3 1c-13,9 -26,9 -39,0 13,-4 26,-4 39,0zm24 53c-9,-9 -22,-15 -35,-16l-5 8c-3,-1 -5,-1 -7,0l-5 -8c-14,2 -26,7 -35,16 9,15 25,25 44,25 18,0 34,-10 43,-25zm-51 14l5 -18c2,-1 4,-1 5,0l5 18 -7 8 -8 -8z"
        fill="#ff2e63"
      />
    </svg>
  );
}

/** One square with a pause sign: only this app. */
export function PausedOne(): JSX.Element {
  return (
    <svg width="34" height="34" viewBox="0 0 34 34" stroke="currentColor" stroke-width="2" aria-hidden="true">
      <path d="M7 7h20v20H7z" fill="var(--panel-2)" />
      <path d="M14 12.5v9M20 12.5v9" stroke-width="2.6" />
    </svg>
  );
}

/** A stack of squares with a pause sign: a whole check. */
export function PausedAll(): JSX.Element {
  return (
    <svg width="34" height="34" viewBox="0 0 34 34" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
      <path d="M12 7V2h20v20h-5" />
      <path d="M7 12V7h20v20h-5" />
      <path d="M2 12h20v20H2z" fill="var(--panel-2)" />
      <path d="M9 17.5v9M15 17.5v9" stroke-width="2.6" />
    </svg>
  );
}
