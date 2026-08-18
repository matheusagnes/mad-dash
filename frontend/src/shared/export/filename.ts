// Download file naming, shared by the studio and the embed so an exported
// file is named the same wherever it came from.

/** Local calendar date as YYYY-MM-DD (never UTC — the user's "today"). */
function today(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/**
 * `{name}-{YYYY-MM-DD}` with the name reduced to a filesystem-safe slug:
 * path/reserved characters and whitespace collapse to single dashes, accents
 * are preserved (modern filesystems handle them and they keep names readable).
 * Falls back to `widget` when the name has nothing usable left.
 */
export function exportFileName(name: string, date: Date = new Date()): string {
  const slug = name
    .replace(/[\\/:*?"<>|]+/g, ' ')
    .replace(/\s+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 80);
  return `${slug || 'widget'}-${today(date)}`;
}
