// State for a form. A press on a button right after typing runs before the page is drawn
// again, so the newest value is read from here and never from what was drawn.

import { useRef, useState } from 'preact/hooks';

export function useLatest<T>(start: () => T): { now: T; get: () => T; change: (f: (x: T) => void) => void } {
  const [now, setNow] = useState(start),
    latest = useRef(now);
  return {
    now,
    get: () => latest.current,
    change: (f) => {
      const next = structuredClone(latest.current);
      f(next);
      latest.current = next;
      setNow(next);
    },
  };
}
