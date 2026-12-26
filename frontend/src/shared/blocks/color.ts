// Colors as numbers: mixing them, and whether a text on one is read.

function rgb(color: string): [number, number, number] | null {
  const hex = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(color.trim())?.[1];
  if (hex) {
    const full = hex.length === 3 ? [...hex].map((c) => c + c).join('') : hex;
    return [0, 2, 4].map((i) => parseInt(full.slice(i, i + 2), 16)) as [number, number, number];
  }
  const parts = /^rgba?\(\s*(\d+)[\s,]+(\d+)[\s,]+(\d+)/.exec(color);
  return parts ? [Number(parts[1]), Number(parts[2]), Number(parts[3])] : null;
}

/** A color as #rrggbb, or null for a text that is not one. */
export const toHex = (color: string): string | null => rgb(color) && mix(color, '#ffffff', 1);

/** `share` of a color over another one. */
export function mix(color: string, over: string, share: number): string {
  const [a, b] = [rgb(color), rgb(over)];
  if (!a || !b) return color;
  return `#${a
    .map((v, i) =>
      Math.round(v * share + b[i]! * (1 - share))
        .toString(16)
        .padStart(2, '0'),
    )
    .join('')}`;
}

function luminance(color: string): number {
  const [r, g, b] = (rgb(color) ?? [0, 0, 0]).map((v) => {
    const c = v / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  }) as [number, number, number];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

export function contrast(a: string, b: string): number {
  const [x, y] = [luminance(a), luminance(b)];
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

/** Black or white, whichever is read better over a color: always 4.5 to 1, or more. */
export function inkOn(color: string): string {
  const best = contrast(color, '#ffffff') >= contrast(color, '#111827') ? '#ffffff' : '#111827';
  // Between the two there are a few colors that only a full black is read on.
  return contrast(color, best) >= 4.5 ? best : '#000000';
}
