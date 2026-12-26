/**
 * The part of `Intl` that the charts use, for the JavaScript engine of the server, which has
 * none. It writes what a browser does; `intl.test.ts` compares the two.
 */
import type { LocaleData } from './intl-data';
import { wayKey } from './intl-data';

/** A number as its digits and where the point goes: 12.5 is ['125', 2]. */
type Digits = [digits: string, point: number];

function digitsOf(value: number): Digits {
  const [mantissa, exponent] = Math.abs(value).toExponential().split('e');
  return value === 0 ? ['0', 1] : [mantissa.replace('.', ''), Number(exponent) + 1];
}

/** Rounds the number as it is written, half away from zero: 1.005 is 1.01. */
function round([digits, point]: Digits, most: number): Digits {
  const keep = point + most;
  if (keep >= digits.length) return [digits, point];
  if (keep < 0) return ['0', 1];
  const isUp = digits[keep] >= '5';
  const kept = digits.slice(0, keep).split('');
  if (!isUp) return kept.some((d) => d !== '0') ? [kept.join(''), point] : ['0', 1];
  let i = kept.length - 1;
  for (; i >= 0 && kept[i] === '9'; i--) kept[i] = '0';
  if (i >= 0) kept[i] = String(Number(kept[i]) + 1);
  else kept.unshift('1');
  return [kept.join(''), i >= 0 ? point : point + 1];
}

export function createIntl(data: Record<string, LocaleData>) {
  const of = (locale: string): LocaleData => data[locale] ?? data['pt-BR'];

  class NumberFormat {
    private readonly l: LocaleData;
    private readonly o: Intl.NumberFormatOptions;
    private readonly least: number;
    private readonly most: number;

    constructor(locale: string, options: Intl.NumberFormatOptions = {}) {
      this.l = of(locale);
      this.o = options;
      const money = options.style === 'currency' ? this.money()[3] : null;
      const { minimumFractionDigits: least, maximumFractionDigits: most } = options;
      const [usualLeast, usualMost] =
        money === null ? [0, options.style === 'percent' ? 0 : 3] : [money, money];
      this.least = least ?? Math.min(usualLeast, most ?? usualLeast);
      this.most = most ?? Math.max(usualMost, this.least);
    }

    private money(): [string, string, string, number] {
      const code = this.o.currency ?? '';
      if (!/^[A-Za-z]{3}$/.test(code)) throw new RangeError(`Invalid currency code : ${code}`);
      const known = this.l.currencies[code.toUpperCase()];
      if (known) return known;
      // A code that nobody has is written as it is, where the others go.
      const [before, after, symbol] = this.l.currencies.CHF;
      return [before.replace(symbol, code), after.replace(symbol, code), code, 2];
    }

    format(value: number): string {
      const { style, notation, signDisplay } = this.o;
      let [digits, point] = digitsOf(value);
      if (style === 'percent' && value !== 0) point += 2;
      let before = '';
      let after = style === 'percent' ? this.l.percent : '';
      if (style === 'currency') [before, after] = this.money();
      let { groupFrom } = this.l;
      if (notation === 'compact') {
        groupFrom = 5;
        const sizes = style === 'currency' ? this.l.compactMoney : this.l.compact;
        const at = (size: number) => sizes[Math.max(0, Math.min(size, sizes.length - 1))];
        let [power, text] = at(point - 1);
        const rounded = round([digits, point - power], this.most);
        // 999,999 is 1M, and not 1000K.
        if (rounded[1] > point - power) {
          [power, text] = at(point);
          [digits, point] = [rounded[0], point + 1];
        }
        point -= power;
        if (style === 'currency') after = text.replace('¤', this.money()[2]);
        else after += text;
      }
      [digits, point] = round([digits, point], this.most);

      const isZero = /^0*$/.test(digits);
      const isNegative = value < 0 || Object.is(value, -0);
      let sign = isNegative ? '-' : '';
      if (signDisplay === 'exceptZero') sign = isZero ? '' : isNegative ? '-' : '+';
      return sign + before + this.write(digits, point, groupFrom) + after;
    }

    private write(digits: string, point: number, groupFrom: number): string {
      const padded = point <= 0 ? '0'.repeat(1 - point) + digits : digits.padEnd(point, '0');
      const from = Math.max(point, 1);
      let integer = padded.slice(0, from);
      const fraction = padded.slice(from).replace(/0+$/, '').padEnd(this.least, '0');
      if (integer.length >= groupFrom) {
        integer = integer.replace(/\B(?=(\d{3})+(?!\d))/g, this.l.group);
      }
      return fraction ? integer + this.l.decimal + fraction : integer;
    }
  }

  class DateTimeFormat {
    private readonly way: LocaleData['dates'][string];

    constructor(locale: string, options: Intl.DateTimeFormatOptions) {
      const key = wayKey(options);
      this.way = of(locale).dates[key];
      if (!this.way) throw new RangeError(`No chart writes dates with ${key}`);
    }

    private parts(date: Date) {
      const day = String(date.getUTCDate());
      return {
        day: this.way.twoDigits ? day.padStart(2, '0') : day,
        month: this.way.months[date.getUTCMonth()],
        year: String(date.getUTCFullYear()),
        weekday: this.way.weekdays[date.getUTCDay()],
      };
    }

    /** Always in UTC, as the charts ask. */
    format(value: Date | number): string {
      const said = this.parts(new Date(value));
      return this.way.parts.map((it) => (typeof it === 'string' ? it : said[it.part])).join('');
    }

    formatRange(from: Date, to: Date): string {
      const [first, last] = [this.parts(from), this.parts(to)];
      const changed = (['year', 'month', 'day'] as const).find(
        (part) => first[part] !== last[part],
      );
      if (!changed) return this.format(from);
      const seen = new Set<string>();
      return this.way.ranges[changed]
        .map((it) => {
          if (typeof it === 'string') return it;
          const said = seen.has(it.part) ? last : first;
          seen.add(it.part);
          return said[it.part];
        })
        .join('');
    }
  }

  return { NumberFormat, DateTimeFormat };
}
