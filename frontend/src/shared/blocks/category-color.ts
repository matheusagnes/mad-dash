/** Automatic categorical colors; mirrored by backend-go/engine/block. Explicit colors win. */
export function categoryColor(label: string): string {
  // FNV-1a over UTF-8 bytes. Never depend on the visible subset, index or locale.
  let hash = 2166136261;
  for (const byte of new TextEncoder().encode(label)) {
    hash = Math.imul(hash ^ byte, 16777619) >>> 0;
  }
  return `var(--c-${(hash % 6) + 1})`;
}
