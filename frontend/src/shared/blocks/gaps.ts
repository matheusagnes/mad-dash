/** The numbers of a series, with null where there was none. */
export function gaps(values: number[], missing: number[] | undefined): Array<number | null> {
  return missing === undefined ? values : values.map((v, i) => (missing.includes(i) ? null : v));
}
