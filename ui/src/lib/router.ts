// The address bar is the one place that says which page is open, so a refresh, a
// shared link and the back button all work.

import { signal } from '@preact/signals';

export const path = signal(location.pathname);

window.addEventListener('popstate', () => (path.value = location.pathname));

export function go(to: string, replace = false): void {
  if (to === path.value) return;
  history[replace ? 'replaceState' : 'pushState'](null, '', to);
  path.value = to;
}

/** For a link: goes there without loading the page again, unless a new tab is wanted. */
export const link = (to: string) => ({
  href: to,
  onClick: (e: MouseEvent) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button) return;
    e.preventDefault();
    go(to);
  },
});

export const parts = () => path.value.split('/').filter(Boolean).map(decodeURIComponent);
export const appPath = (host: string, name: string) => `/apps/${encodeURIComponent(host)}/${encodeURIComponent(name)}`;
