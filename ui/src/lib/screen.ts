// How wide the screen is, the theme, and small things this browser remembers.

import { computed, effect, signal } from '@preact/signals';

export const width = signal(innerWidth);
window.addEventListener('resize', () => (width.value = innerWidth));

/** Under this the two halves of the dashboard don't fit side by side. */
export const narrow = computed(() => width.value < 980);
export const phone = computed(() => width.value < 700);

/** What this browser remembers. A private window forgets it when it closes. */
export function remember<T>(key: string, value?: T): T | undefined {
  try {
    if (value !== undefined) localStorage.setItem(`chowkidar.${key}`, JSON.stringify(value));
    const kept = localStorage.getItem(`chowkidar.${key}`);
    return kept === null ? undefined : (JSON.parse(kept) as T);
  } catch {
    return value;
  }
}

const system = matchMedia('(prefers-color-scheme: light)');
const systemLight = signal(system.matches);
system.addEventListener('change', (e) => (systemLight.value = e.matches));

type Theme = 'auto' | 'light' | 'dark';
/** The theme from the settings, and the one picked with the button on this device. */
export const wantedTheme = signal<Theme>('auto');
const pickedTheme = signal<Theme | undefined>(remember<Theme>('theme'));

export const theme = computed(() => {
  const t = pickedTheme.value ?? wantedTheme.value;
  return t === 'auto' ? (systemLight.value ? 'light' : 'dark') : t;
});
export const flipTheme = () => (pickedTheme.value = remember('theme', theme.value === 'dark' ? 'light' : 'dark'));

effect(() => {
  document.documentElement.dataset.theme = theme.value;
});

/** Keeps the page behind an open sheet still. */
export function holdPage(on: boolean): void {
  document.documentElement.style.overflow = on ? 'hidden' : '';
}
