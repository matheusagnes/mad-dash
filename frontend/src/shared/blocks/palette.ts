// The colors of an organization, over the ones of the product.

/** How many colors the charts take turns with. */
export const PALETTE_SIZE = 6;

/**
 * Puts the colors in the variables that every chart reads, from the first one on. Without
 * them, or with fewer, the ones of the product stay. `from` leaves the first ones alone.
 */
export function applyPalette(palette: string[] | null | undefined, from = 0): void {
  if (typeof document === 'undefined') return;
  const { style } = document.documentElement;
  for (let i = from; i < PALETTE_SIZE; i++) {
    const color = palette?.[i];
    if (color) style.setProperty(`--c-${i + 1}`, color);
    else style.removeProperty(`--c-${i + 1}`);
  }
}
