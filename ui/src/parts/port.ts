// Where everything in the container port stands, for a page of any width.

/** The size of one container with its gaps, and of the picture; the ground is at GROUND. */
export const BOX = { width: 166, height: 62 },
  HEIGHT = 580,
  GROUND = 560;

/** How high the containers are stacked, from left to right, over and over. */
const STACKS = [4, 4, 4, 3, 3, 2, 4, 3, 2, 5, 3];
const TINTS = 5,
  CRANE_EVERY = 450;

export interface Container {
  x: number;
  y: number;
  tint: number;
  name: string;
}

/** The containers for a width. The names are written over and over, so none stays blank. */
export function containers(width: number, names: readonly string[]): Container[] {
  const columns = Math.ceil(width / BOX.width),
    out: Container[] = [];
  for (let row = 0; row < Math.max(...STACKS); row++)
    for (let column = 0; column < columns; column++) {
      if (row >= STACKS[column % STACKS.length]!) continue;
      out.push({
        x: column * BOX.width - 10,
        y: GROUND - (row + 1) * BOX.height,
        tint: (column * 7 + row * 3) % TINTS,
        name: names[out.length % names.length]!,
      });
    }
  return out;
}

/** Where each crane stands. */
export const cranes = (width: number): number[] => Array.from({ length: Math.ceil(width / CRANE_EVERY) }, (_, i) => 110 + i * CRANE_EVERY);
