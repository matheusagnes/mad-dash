import { render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import type { Brand, BrandImage } from '../look';
import { BrandLogo } from './BrandLogo';

const file = (last: string, width: number, height: number): BrandImage => ({
  url: `/api/public/v1/brand/01maq91dv3qtzvje5ax84xhv${last}`,
  width,
  height,
});
const show = (brand: Partial<Brand>) =>
  render(<BrandLogo brand={brand as Brand} base="https://bi.example" name="Acme" />);

it.each([
  [160, 40, '160px'],
  [16, 4, '160px'],
  [1000, 100, '200px'],
  [30, 60, '20px'],
])('gives a logo of %i by %i a width, which an SVG may not have', (width, height, want) => {
  show({ logo: file('01', width, height) });
  expect(screen.getByRole('img', { name: 'Acme' }).style.width).toBe(want);
});

it('has one for each mode, and nothing from another address', () => {
  const { container, unmount } = show({ logo: file('01', 4, 1), logoDark: file('02', 4, 1) });
  expect([...container.querySelectorAll('img')].map((i) => i.className)).toEqual([
    'blogo blogo-light',
    'blogo blogo-dark',
  ]);
  unmount();
  show({ logo: { ...file('01', 4, 1), url: 'https://evil.example/a.svg' } });
  expect(screen.queryByRole('img')).toBeNull();
});
