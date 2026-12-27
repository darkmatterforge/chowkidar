import { describe, expect, it } from 'vitest';
import { BOX, containers, cranes, GROUND } from './port';

describe('the container port', () => {
  it('reaches across a page of any width', () => {
    for (const width of [320, 1440, 3840]) {
      const ground = containers(width, ['web']).filter((c) => c.y === GROUND - BOX.height);
      expect(Math.max(...ground.map((c) => c.x)) + BOX.width, `${width}`).toBeGreaterThanOrEqual(width - 10);
      expect(cranes(width).length).toBeGreaterThan(0);
    }
  });
  it('starts the names again when they run out', () => {
    expect(
      containers(1440, ['web', 'mail'])
        .slice(0, 3)
        .map((c) => c.name),
    ).toEqual(['web', 'mail', 'web']);
  });
});
