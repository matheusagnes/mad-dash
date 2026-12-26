/** The accounts that who buys ads does every day. Everything happens in the browser. */
export type Unit = 'money' | 'count' | 'percent' | 'times' | 'months';

interface Calculator<F extends string, R extends string> {
  fields: ReadonlyArray<{ name: F; unit: Unit }>;
  results: ReadonlyArray<{ name: R; unit: Unit }>;
  /** Percents go in and come out as fractions. */
  calculate: (given: Record<F, number>) => Record<R, number>;
}

const calculator = <F extends string, R extends string>(one: Calculator<F, R>) =>
  one as unknown as Calculator<string, string>;

export const CALCULATORS = {
  ads: calculator({
    fields: [
      { name: 'spend', unit: 'money' },
      { name: 'impressions', unit: 'count' },
      { name: 'clicks', unit: 'count' },
      { name: 'conversions', unit: 'count' },
      { name: 'revenue', unit: 'money' },
    ],
    results: [
      { name: 'cpm', unit: 'money' },
      { name: 'ctr', unit: 'percent' },
      { name: 'cpc', unit: 'money' },
      { name: 'conversionRate', unit: 'percent' },
      { name: 'cpa', unit: 'money' },
      { name: 'roas', unit: 'times' },
      { name: 'roi', unit: 'percent' },
    ],
    calculate: ({ spend, impressions, clicks, conversions, revenue }) => ({
      cpm: (spend / impressions) * 1000,
      ctr: clicks / impressions,
      cpc: spend / clicks,
      conversionRate: conversions / clicks,
      cpa: spend / conversions,
      roas: revenue / spend,
      roi: (revenue - spend) / spend,
    }),
  }),
  customer: calculator({
    fields: [
      { name: 'investment', unit: 'money' },
      { name: 'customers', unit: 'count' },
      { name: 'ticket', unit: 'money' },
      { name: 'purchases', unit: 'count' },
      { name: 'stay', unit: 'months' },
      { name: 'margin', unit: 'percent' },
    ],
    results: [
      { name: 'cac', unit: 'money' },
      { name: 'ltv', unit: 'money' },
      { name: 'ratio', unit: 'times' },
      { name: 'payback', unit: 'months' },
    ],
    calculate: ({ investment, customers, ticket, purchases, stay, margin }) => {
      const cac = investment / customers;
      const monthly = ticket * purchases * margin;
      return { cac, ltv: monthly * stay, ratio: (monthly * stay) / cac, payback: cac / monthly };
    },
  }),
  funnel: calculator({
    fields: [
      { name: 'target', unit: 'money' },
      { name: 'ticket', unit: 'money' },
      { name: 'closing', unit: 'percent' },
      { name: 'leadRate', unit: 'percent' },
      { name: 'clickCost', unit: 'money' },
    ],
    results: [
      { name: 'sales', unit: 'count' },
      { name: 'leads', unit: 'count' },
      { name: 'visits', unit: 'count' },
      { name: 'budget', unit: 'money' },
      { name: 'expectedRoas', unit: 'times' },
    ],
    calculate: ({ target, ticket, closing, leadRate, clickCost }) => {
      // There is no half of a sale, and each step needs the whole one before it.
      const sales = whole(target / ticket);
      const leads = whole(sales / closing);
      const visits = whole(leads / leadRate);
      const budget = visits * clickCost;
      return { sales, leads, visits, budget, expectedRoas: (sales * ticket) / budget };
    },
  }),
  limit: calculator({
    fields: [
      { name: 'ticket', unit: 'money' },
      { name: 'margin', unit: 'percent' },
    ],
    results: [
      { name: 'maxCpa', unit: 'money' },
      { name: 'minRoas', unit: 'times' },
    ],
    calculate: ({ ticket, margin }) => ({ maxCpa: ticket * margin, minRoas: 1 / margin }),
  }),
} as const;

export type CalculatorName = keyof typeof CALCULATORS;

/** The next whole number, but for what the fractions of a computer add: 9 / 0.09 is 100. */
const whole = (value: number) => Math.ceil(Number(value.toPrecision(12)));

/** Each result needs only some of the fields: without the others it is NaN, and is left empty. */
export function resultsOf(
  name: CalculatorName,
  given: Record<string, number>,
): Record<string, number | null> {
  const { fields, results, calculate } = CALCULATORS[name];
  const all = calculate(
    Object.fromEntries(fields.map((one) => [one.name, given[one.name] ?? NaN])),
  );
  return Object.fromEntries(
    results.map((one) => [one.name, Number.isFinite(all[one.name]) ? all[one.name] : null]),
  );
}
