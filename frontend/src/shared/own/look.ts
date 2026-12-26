/** The colors of the page, for a frame that cannot read them. */
const NAMES = [
  '--ink',
  '--ink-2',
  '--muted',
  '--line',
  '--grid',
  '--surface',
  '--pos',
  '--warn',
  '--neg',
  '--c-1',
  '--c-2',
  '--c-3',
  '--c-4',
  '--c-5',
  '--c-6',
];

export function frameColors(): Record<string, string> {
  const style = getComputedStyle(document.documentElement);
  return Object.fromEntries(
    NAMES.map((name) => [name, style.getPropertyValue(name).trim()]).filter(([, color]) => color),
  );
}

export function themeOf(): 'light' | 'dark' {
  const chosen = document.documentElement.getAttribute('data-theme');
  if (chosen === 'light' || chosen === 'dark') return chosen;
  return window.matchMedia?.('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}
