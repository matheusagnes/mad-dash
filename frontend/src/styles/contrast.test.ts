import { readFileSync } from 'node:fs';
import postcss from 'postcss';
import { expect, it } from 'vitest';

// WCAG relative luminance; exercise actual shipped default tokens, including
// the tinted badges whose background lowers contrast compared with white.
const rgb = (value: string) => {
  if (value.startsWith('#'))
    return [1, 3, 5].map((offset) => parseInt(value.slice(offset, offset + 2), 16) / 255);
  const [h, saturation, lightness] = value.split(/\s+/).map(parseFloat);
  const s = saturation / 100,
    l = lightness / 100;
  const a = s * Math.min(l, 1 - l);
  return [0, 8, 4].map((n) => {
    const k = (n + h / 30) % 12;
    return l - a * Math.max(-1, Math.min(k - 3, 9 - k, 1));
  });
};
const luminance = (color: number[]) =>
  color.reduce(
    (sum, channel, i) =>
      sum +
      [0.2126, 0.7152, 0.0722][i] *
        (channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4),
    0,
  );
const contrast = (a: number[], b: number[]) => {
  const [low, high] = [luminance(a), luminance(b)].sort((a, b) => a - b);
  return (high + 0.05) / (low + 0.05);
};

for (const file of ['tokens.css', '../embed/embed.css']) {
  for (const theme of ['light', 'dark']) {
    it(`${file} ${theme}: small result text and status badges meet 4.5:1 on both surfaces`, () => {
      const css = postcss.parse(readFileSync(new URL(file, import.meta.url), 'utf8'));
      const tokens: Record<string, string> = {};
      for (const node of css.nodes) {
        if (node.type !== 'rule') continue;
        if (
          node.selector === ':root' ||
          (theme === 'dark' &&
            (node.selector.includes('.dark') || node.selector.includes("data-theme='dark'")))
        ) {
          node.walkDecls((decl) => {
            tokens[decl.prop] = decl.value;
          });
        }
      }
      if (file === 'tokens.css') {
        const error = rgb(tokens['--destructive']);
        const foreground = rgb(tokens['--destructive-foreground']);
        for (const surface of ['--background', '--card', '--popover']) {
          const background = rgb(tokens[surface]);
          expect(contrast(error, background), `error text on ${surface}`).toBeGreaterThanOrEqual(
            4.5,
          );
          const hover = error.map((channel, i) => channel * 0.9 + background[i] * 0.1);
          expect(
            contrast(foreground, hover),
            `destructive hover on ${surface}`,
          ).toBeGreaterThanOrEqual(4.5);
        }
        expect(contrast(error, foreground), 'destructive button text').toBeGreaterThanOrEqual(4.5);
      }
      for (const surface of ['--surface', '--surface-2']) {
        for (const text of ['--ink', '--ink-2', '--muted', '--pos', '--warn', '--neg']) {
          expect(tokens[text]).toMatch(/^#[0-9a-f]{6}$/i);
          const foreground = rgb(tokens[text]);
          const background = rgb(tokens[surface]);
          expect(contrast(foreground, background), `${text} on ${surface}`).toBeGreaterThanOrEqual(
            4.5,
          );
          if (['--muted', '--pos', '--warn', '--neg'].includes(text)) {
            const alpha = text === '--muted' ? 0.12 : 0.14;
            const tint = background.map(
              (channel, i) => foreground[i] * alpha + channel * (1 - alpha),
            );
            expect(
              contrast(foreground, tint),
              `${text} badge on ${surface}`,
            ).toBeGreaterThanOrEqual(4.5);
          }
        }
      }
    });
  }
}
