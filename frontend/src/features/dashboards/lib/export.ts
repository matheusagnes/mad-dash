// XLSX export helpers (sheet naming rules live here so the view page and the
// fullscreen overlay agree).

/**
 * Excel-safe sheet name: strips the forbidden characters []:*?/\ and clamps
 * to 31 chars. Pass `used` to deduplicate across a workbook ("Name (2)", …).
 */
export function xlsxSheetName(name: string, used?: Set<string>): string {
  const base = (name.replace(/[[\]:*?/\\]/g, ' ').replace(/\s+/g, ' ').trim() || 'Sheet').slice(0, 31);
  if (!used) return base;
  let candidate = base;
  for (let i = 2; used.has(candidate); i++) {
    const suffix = ` (${i})`;
    candidate = base.slice(0, 31 - suffix.length) + suffix;
  }
  used.add(candidate);
  return candidate;
}
