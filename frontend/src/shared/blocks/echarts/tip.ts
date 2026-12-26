// ECharts puts what a tooltip answers in the page as HTML. A name comes from the data, and a
// unit or a prefix from whoever edits, so all of them are text here: only `tip` writes tags,
// and `tooltipOf` takes nothing else.

const written = Symbol('html');

export interface Tip {
  readonly [written]: string;
}

type Part = string | number | Tip;

function html(part: Part): string {
  if (typeof part === 'object') return part[written];
  return String(part).replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
}

/** The tags of the template stay, and what goes between them is text, or another tip. */
export function tip(tags: TemplateStringsArray, ...parts: Part[]): Tip {
  return { [written]: String.raw({ raw: tags }, ...parts.map(html)) };
}

export function lines(first: Tip, ...rest: Tip[]): Tip {
  return rest.reduce((above, line) => tip`${above}<br/>${line}`, first);
}

/** The tooltip of a chart that writes its own text. */
export function tooltipOf<P>(
  base: Record<string, unknown>,
  write: (params: P) => Tip,
  options: Record<string, unknown> = {},
): Record<string, unknown> {
  return {
    ...(base.tooltip as object),
    ...options,
    formatter: (params: P) => write(params)[written],
  };
}

/** The same tooltip of one point, with more lines. */
export function extended<P extends { name: string; value: number }>(
  tooltip: Record<string, unknown>,
  more: (params: P) => Tip[],
): Record<string, unknown> {
  const { formatter, valueFormatter, ...rest } = tooltip as {
    formatter?: (params: P) => string;
    valueFormatter?: (value: number) => string;
  };
  return {
    ...rest,
    formatter: (params: P) => {
      const own = formatter
        ? { [written]: formatter(params) }
        : tip`${params.name}<br/><b>${valueFormatter?.(params.value) ?? params.value}</b>`;
      return lines(own, ...more(params))[written];
    },
  };
}
