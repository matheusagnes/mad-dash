// Minimal inline SVG icons for the embed chrome (stroke currentColor) — the
// embed entry deliberately avoids icon libraries to keep its graph lean.

const PATHS: Record<string, string> = {
  refresh: 'M20 11a8 8 0 1 0-2.3 6M20 5v6h-6',
  expand: 'M14 4h6v6M10 20H4v-6M20 4l-7 7M4 20l7-7',
  close: 'M6 6l12 12M18 6L6 18',
  download: 'M12 4v11M7 10l5 5 5-5M5 20h14',
  // Sheet/document — distinguishes the CSV action from the XLSX one.
  file: 'M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8l-5-5zM14 3v5h5M9 13h6M9 17h4',
  lock: 'M7 11V8a5 5 0 0 1 10 0v3M6 11h12v9H6v-9z',
  search: 'M10.5 4a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13zM20 20l-4.9-4.9',
  // Funnel — the phone-width filter drawer's toggle.
  filter: 'M3 5h18l-7 8v6l-4 2v-8L3 5z',
  chevron: 'M6 9l6 6 6-6',
  // A pointer: what a click on the numbers opens.
  points: 'M4 4l6.5 16 2.3-6.7L19.5 11 4 4z',
  // Sliders: another question for the same data.
  ask: 'M4 7h9M17 7h3M4 17h3M11 17h9M15 4.5v5M9 14.5v5',
};

export function EIcon({ name, size = 14 }: { name: keyof typeof PATHS | string; size?: number }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d={PATHS[name] ?? ''} />
    </svg>
  );
}
