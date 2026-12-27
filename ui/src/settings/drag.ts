// Dragging rows of a list into another order, with a mouse, a finger or a pen.

import { useRef, useState } from 'preact/hooks';

/** How near the edge of the window the page starts to scroll along, and how fast. */
const EDGE = 70,
  SPEED = 14;

/** Where a row dropped at height `y` belongs, given the middle of every row. */
export const placeAt = (middles: number[], y: number): number => middles.filter((m) => m < y).length;

export interface Drag {
  /** The row that is held, or -1. */
  from: number;
  /** The gap it would drop into: 0 is above the first row. */
  gap: number;
  /** What a row's handle needs. The rows are the children of the list that carry `data-row`. */
  handle: (i: number) => { onPointerDown: (e: PointerEvent) => void };
}

export function useDrag(drop: (from: number, to: number) => void): Drag {
  const [held, setHeld] = useState({ from: -1, gap: -1 }),
    latest = useRef(drop);
  latest.current = drop;
  const start = (from: number) => (e: PointerEvent) => {
    const grip = e.currentTarget as HTMLElement,
      list = grip.closest('[data-rows]');
    if (!list || e.button) return;
    e.preventDefault();
    grip.setPointerCapture(e.pointerId);
    let y = e.clientY,
      gap = from,
      frame = 0;
    const look = () => {
      const near = y < EDGE ? -1 : y > innerHeight - EDGE ? 1 : 0;
      if (near) scrollBy(0, near * SPEED);
      gap = placeAt(
        [...list.querySelectorAll(':scope > [data-row]')].map((r) => {
          const b = r.getBoundingClientRect();
          return b.top + b.height / 2;
        }),
        y,
      );
      setHeld((h) => (h.from === from && h.gap === gap ? h : { from, gap }));
      frame = requestAnimationFrame(look);
    };
    const move = (m: PointerEvent) => (y = m.clientY);
    const stop = (done: boolean) => {
      cancelAnimationFrame(frame);
      ends.abort();
      setHeld({ from: -1, gap: -1 });
      const to = gap > from ? gap - 1 : gap; // its own place closes up behind it
      if (done && to !== from) latest.current(from, to);
    };
    const ends = new AbortController(),
      on = { signal: ends.signal };
    grip.addEventListener('pointermove', move, on);
    grip.addEventListener('pointerup', () => stop(true), on);
    grip.addEventListener('pointercancel', () => stop(false), on);
    window.addEventListener('keydown', (k) => k.key === 'Escape' && stop(false), on);
    look();
  };
  return { ...held, handle: (i) => ({ onPointerDown: start(i) }) };
}
