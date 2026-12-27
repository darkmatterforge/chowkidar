import { describe, expect, it } from 'vitest';
import { BOX, containers, cranes, GROUND, type Label } from './port';

const label = (name: string, light: Label['light'] = 'good') => ({ name, light });

describe('the container port', () => {
  it('reaches across a page of any width', () => {
    for (const width of [320, 1440, 3840]) {
      const ground = containers(width, []).filter((c) => c.y === GROUND - BOX.height);
      expect(Math.max(...ground.map((c) => c.x)) + BOX.width, `${width}`).toBeGreaterThanOrEqual(width - 10);
      expect(cranes(width).length).toBeGreaterThan(0);
    }
  });
  it('puts the first apps on the ground, next to each other', () => {
    const [a, b, c] = containers(1440, [label('plex'), label('sonarr', 'bad')]);
    expect([a!.name, b!.name, c!.name]).toEqual(['plex', 'sonarr', '']);
    expect([a!.light, b!.light, c!.light]).toEqual(['good', 'bad', '']);
    expect(a!.y).toBe(b!.y);
  });
  it('cuts a name that doesn’t fit on its container', () => {
    expect(containers(400, [label('platform-observability')])[0]!.name).toBe('platform-obs…');
  });
});
