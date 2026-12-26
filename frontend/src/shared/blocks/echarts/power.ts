// The scale of a power: a distance on the axis is the square root of the number. Large numbers do
// not hide the small ones, as with a logarithm, and zero and negatives still have a place.
// The library has no such axis, so what it draws are the roots and what it writes are the numbers.

type Option = Record<string, unknown>;
type Write = (value: number | null, ...rest: unknown[]) => string;

const root = (n: number) => Math.sign(n) * Math.sqrt(Math.abs(n));
/** The digits after the 12th are only what the root lost. */
const back = (n: number) => Number((n * Math.abs(n)).toPrecision(12));

const rooted = (value: unknown) => (typeof value === 'number' ? root(value) : value);
const written =
  (write: unknown) =>
  (value: number | null, ...rest: unknown[]) =>
    (write as Write)(typeof value === 'number' ? back(value) : value, ...rest);

function item(one: unknown): unknown {
  if (Array.isArray(one)) return [one[0], rooted(one[1])];
  if (one !== null && typeof one === 'object') {
    const point = one as { value: unknown };
    return { ...point, value: item(point.value) };
  }
  return rooted(one);
}

function measured(axis: Option): Option {
  const label = axis.axisLabel as Option;
  return {
    ...axis,
    min: rooted(axis.min),
    max: rooted(axis.max),
    axisLabel: { ...label, formatter: written(label.formatter) },
  };
}

function sayer(tooltip: unknown): Option {
  const { valueFormatter, ...rest } = tooltip as Option;
  return valueFormatter ? { ...rest, valueFormatter: written(valueFormatter) } : rest;
}

/** The option of a chart whose numbers go along `axis`, or along the first of two. */
export function powered(option: Option, axis: 'xAxis' | 'yAxis'): Option {
  const axes = option[axis] as Option | Option[];
  return {
    ...option,
    [axis]: Array.isArray(axes) ? [measured(axes[0]!), ...axes.slice(1)] : measured(axes),
    tooltip: sayer(option.tooltip),
    series: (option.series as Option[]).map((series) => {
      if (series.yAxisIndex === 1) return series;
      const label = series.label as Option | undefined;
      const mark = series.markLine as (Option & { data: Option[] }) | undefined;
      return {
        ...series,
        data: (series.data as unknown[]).map(item),
        ...(series.tooltip ? { tooltip: sayer(series.tooltip) } : {}),
        ...(label && {
          label: {
            ...label,
            formatter: (params: { value: number }) =>
              (label.formatter as (params: Option) => string)({
                ...params,
                value: back(params.value),
              }),
          },
        }),
        ...(mark && {
          markLine: {
            ...mark,
            data: mark.data.map((line) =>
              axis in line ? { ...line, [axis]: rooted(line[axis]) } : line,
            ),
          },
        }),
      };
    }),
  };
}

/** The two ends of a straight line as many points: it bends when the axis is not even. */
export function bent([from, to]: [number, number][], scale: 'log' | 'power'): [number, number][] {
  const STEPS = 60;
  const points = Array.from({ length: STEPS + 1 }, (_, i): [number, number] => [
    from![0] + ((to![0] - from![0]) * i) / STEPS,
    from![1] + ((to![1] - from![1]) * i) / STEPS,
  ]);
  return scale === 'log' ? points.filter(([, y]) => y > 0) : points;
}
