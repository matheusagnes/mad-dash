import { PALETTE_SIZE } from './palette';

const PALETTE = Array.from({ length: PALETTE_SIZE }, (_, i) => `var(--c-${i + 1})`);

/** Automatic categorical colors; mirrored by backend/engine/block. Explicit colors win. */
export function categoryColor(label: string): string {
  // FNV-1a over UTF-8 bytes. Never depend on the visible subset, index or locale.
  let hash = 2166136261;
  for (const byte of new TextEncoder().encode(label)) {
    hash = Math.imul(hash ^ byte, 16777619) >>> 0;
  }
  return PALETTE[hash % PALETTE_SIZE]!;
}

/**
 * The colors of the categories of one chart. Two names may ask for the same one: then the
 * second, by the alphabet and not by the position, takes the next that is free. With more
 * names than colors they repeat, but never side by side.
 */
export function categoryColors(labels: string[]): string[] {
  const beside = new Map<string, Set<string>>();
  labels.forEach((label, i) => {
    const near = beside.get(label) ?? new Set();
    near.add(labels[(i + 1) % labels.length]!).add(labels.at(i - 1)!);
    beside.set(label, near);
  });
  const sorted = [...beside.keys()].sort();
  const first = new Map<string, string>();
  for (const label of sorted) {
    if (!first.has(categoryColor(label))) first.set(categoryColor(label), label);
  }

  const colors = new Map<string, string>();
  const used = new Map(PALETTE.map((color) => [color, 0]));
  for (const label of new Set([...first.values(), ...sorted])) {
    const own = PALETTE.indexOf(categoryColor(label));
    const near = new Set([...beside.get(label)!].map((other) => colors.get(other)));
    const cost = (color: string) => used.get(color)! + (near.has(color) ? labels.length : 0);
    const color = [...PALETTE.slice(own), ...PALETTE.slice(0, own)].reduce((best, next) =>
      cost(next) < cost(best) ? next : best,
    );
    colors.set(label, color);
    used.set(color, used.get(color)! + 1);
  }
  return labels.map((label) => colors.get(label)!);
}
