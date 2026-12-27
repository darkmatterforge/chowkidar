// The picture behind every page: a container port under drifting clouds, and a torch that looks along the containers.
//
// It is drawn twice, dim and lit. The lit one shows only through the torch, a round window that moves one way while
// the picture inside moves back by as much. Nothing is drawn again while it moves, so it costs a phone next to nothing.

import type { JSX } from 'preact';
import { width } from '../lib/screen';
import { BOX, containers, cranes, GROUND, HEIGHT, type Label } from './port';

const SKY = 1600; // the clouds repeat after this many pixels
const PHONE_SCALE = 0.7;

/** Names for before anyone has signed in: a stranger must not learn what runs here. */
const MADE_UP: Label[] = [
  'web',
  'photos',
  'database',
  'music',
  'mail',
  'backup',
  'notes',
  'proxy',
  'films',
  'search',
  'files',
  'cache',
  'wiki',
  'calendar',
  'queue',
  'logs',
  'recipes',
  'maps',
  'books',
  'chat',
  'games',
  'camera',
  'metrics',
  'printer',
].map((name, i) => ({ name, light: i === 9 ? 'bad' : 'good' }));

export function Backdrop(p: { labels?: Label[]; faint?: boolean }): JSX.Element {
  const scale = width.value < 700 ? PHONE_SCALE : 1,
    across = Math.ceil(width.value / scale);
  const yard = (lit: boolean) => <Port width={across} scale={scale} labels={p.labels ?? MADE_UP} lit={lit} />;
  return (
    <div class={`backdrop ${p.faint ? 'faint' : ''}`} aria-hidden="true">
      <div class="stars" />
      <div class="orb" />
      <Clouds kind="far" clouds={FAR} />
      <Clouds kind="near" clouds={NEAR} />
      {yard(false)}
      <div class="torch">{yard(true)}</div>
    </div>
  );
}

function Port(p: { width: number; scale: number; labels: Label[]; lit: boolean }): JSX.Element {
  return (
    <svg
      aria-hidden="true"
      class={`port ${p.lit ? 'lit' : ''}`}
      viewBox={`0 0 ${p.width} ${HEIGHT}`}
      width={p.width * p.scale}
      height={HEIGHT * p.scale}
    >
      {!p.lit && cranes(p.width).map((x) => <Crane key={x} x={x} />)}
      {containers(p.width, p.labels).map((c) => (
        <g key={`${c.x} ${c.y}`} transform={`translate(${c.x} ${c.y})`}>
          <rect class={`tint-${c.tint}`} width={BOX.width - 8} height={BOX.height - 2} rx="3" />
          <path class="ribs" d={RIBS} />
          {c.name && (
            <>
              <rect class="plate" x="16" y="19" width={c.name.length * 7.6 + 14} height="22" rx="2" />
              <text x="22" y="35">
                {c.name}
              </text>
              {c.light && <circle class={c.light} cx="144" cy="14" r="4.5" />}
            </>
          )}
        </g>
      ))}
      <rect class="quay" y={GROUND} width={p.width} height={HEIGHT - GROUND} />
    </svg>
  );
}

const RIBS = `${Array.from({ length: 12 }, (_, i) => `M${9 + i * 12} 7h4v46h-4z`).join('')}M0 55h${BOX.width - 8}v5h-${BOX.width - 8}z`;

function Crane({ x }: { x: number }): JSX.Element {
  return (
    <g class="crane" transform={`translate(${x} ${GROUND - 480})`}>
      <path d="M0 480 26 0h84l26 480M12 240h112" />
      <path class="stay" d="M26 0l98 240M110 0 12 240" />
      <path class="arm" d="M-130 0h380M68-68-130 0M68-68 250 0" />
      <g class="load">
        <path class="stay" d="M-90 0v82M-50 0v82" />
        <path class="box" d="M-100-4h60v10h-60zM-114 82h88v36h-88z" />
      </g>
    </g>
  );
}

/** One cloud: its middle, how wide it is, and how much of it shows. */
type Cloud = [x: number, y: number, width: number, shows: number];
const FAR: Cloud[] = [
  [170, 205, 250, 0.55],
  [640, 250, 300, 0.5],
  [1010, 212, 230, 0.5],
  [1420, 236, 280, 0.5],
];
const NEAR: Cloud[] = [
  [260, 110, 400, 0.9],
  [830, 150, 360, 0.85],
  [1240, 86, 330, 0.8],
];
/** The rounds one cloud is made of, as parts of its width: across, up, and their two radii. */
const ROUNDS = [
  [-0.43, 0.01, 0.1, 0.035],
  [-0.31, 0.035, 0.12, 0.055],
  [-0.18, 0.05, 0.11, 0.075],
  [-0.04, 0.07, 0.14, 0.08],
  [0.11, 0.045, 0.12, 0.07],
  [0.25, 0.04, 0.13, 0.055],
  [0.4, 0.012, 0.11, 0.035],
  [0, -0.012, 0.52, 0.026],
] as const;

function Clouds(p: { kind: 'far' | 'near'; clouds: Cloud[] }): JSX.Element {
  const copies = Math.ceil(width.value / SKY) + 1,
    fill = `cloud-${p.kind}`;
  return (
    <svg aria-hidden="true" class={`clouds ${p.kind}`} width={copies * SKY} height="320">
      <linearGradient id={fill} x1="0" y1="0" x2="0" y2="1">
        <stop class="top" offset="0" />
        <stop class="under" offset="1" />
      </linearGradient>
      {Array.from({ length: copies }, (_, copy) =>
        p.clouds.map(([x, y, w, shows]) => (
          <g key={`${copy} ${x}`} opacity={shows} fill={`url(#${fill})`}>
            {ROUNDS.map(([across, up, rx, ry]) => (
              <ellipse key={across} cx={copy * SKY + x + across * w} cy={y - up * w} rx={rx * w} ry={ry * w} />
            ))}
          </g>
        )),
      )}
    </svg>
  );
}
