// Where everything in the container port stands, for a page of any width.

/** The size of one container with its gaps, and of the picture; the ground is at GROUND. */
export const BOX = { width: 166, height: 62 },
  HEIGHT = 580,
  GROUND = 560;

/** How high the containers are stacked, from left to right, over and over. */
const STACKS = [4, 4, 4, 3, 3, 2, 4, 3, 2, 5, 3];
const TINTS = 5,
  CRANE_EVERY = 450,
  LONGEST = 13;

export interface Container {
  x: number;
  y: number;
  tint: number;
  name: string;
  light: 'good' | 'bad' | '';
}

/** What is written on one container, and its light: none when nobody checks the app. */
export interface Label {
  name: string;
  light: 'good' | 'bad' | '';
}

/** The containers for a width. The labels fill the ground first, so a few apps stand next to each other. */
export function containers(width: number, labels: Label[]): Container[] {
  const columns = Math.ceil(width / BOX.width),
    out: Container[] = [];
  for (let row = 0; row < Math.max(...STACKS); row++)
    for (let column = 0; column < columns; column++) {
      if (row >= STACKS[column % STACKS.length]!) continue;
      const label = labels[out.length];
      out.push({
        x: column * BOX.width - 10,
        y: GROUND - (row + 1) * BOX.height,
        tint: (column * 7 + row * 3) % TINTS,
        name: short(label?.name ?? ''),
        light: label?.light ?? '',
      });
    }
  return out;
}

/** Where each crane stands. */
export const cranes = (width: number): number[] => Array.from({ length: Math.ceil(width / CRANE_EVERY) }, (_, i) => 110 + i * CRANE_EVERY);

const short = (name: string) => (name.length > LONGEST ? `${name.slice(0, LONGEST - 1)}…` : name);
