// @vitest-environment jsdom
import { afterEach, expect, it } from 'vitest';
import { applyPalette } from './palette';

const colors = () =>
  [1, 2, 3].map((i) => document.documentElement.style.getPropertyValue(`--c-${i}`));
afterEach(() => applyPalette(null));

it('puts the colors over the ones of the product, and takes them away', () => {
  applyPalette(['#112233', '#aabbcc']);
  expect(colors()).toEqual(['#112233', '#aabbcc', '']);
  applyPalette(['#445566']);
  expect(colors()).toEqual(['#445566', '', '']);
  applyPalette(undefined);
  expect(colors()).toEqual(['', '', '']);
});

it('leaves alone the color that the page of the customer chose', () => {
  applyPalette(['#112233', '#aabbcc'], 1);
  expect(colors()).toEqual(['', '#aabbcc', '']);
});
