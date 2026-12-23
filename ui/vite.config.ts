// Builds the pages into dist, from where the Go program takes them in. While
// developing, everything that isn't a page comes from a Chowkidar on port 8080.
import preact from '@preact/preset-vite';
import { defineConfig } from 'vitest/config';

const server = 'http://localhost:8080';

export default defineConfig({
  plugins: [preact()],
  test: { include: ['src/**/*.test.ts'] },
  build: { outDir: 'dist', emptyOutDir: true, assetsInlineLimit: 0 },
  server: { proxy: { '/api': server, '/beat': server } },
});
