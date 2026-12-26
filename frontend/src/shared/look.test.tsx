import { afterEach, describe, expect, it } from 'vitest';
import { type Brand, fontCss, gapOf, type Look, lookCss, showIcon, writeStyle } from './look';

const shades = {
  page: '#fafafa',
  surface: '#ffffff',
  surface2: '#f0f0f0',
  ink: '#111111',
  ink2: '#333333',
  muted: '#555555',
  line: '#dddddd',
  grid: '#eeeeee',
  accent: '#0f766e',
  strong: '#0b5a54',
  onAccent: '#ffffff',
  pos: '#166534',
  warn: '#92400e',
  neg: '#b91c1c',
};
const look: Look = { mode: 'auto', light: shades, dark: { ...shades, accent: '#5eead4' } };
const file = '/api/public/v1/brand/01maq91dv3qtzvje5ax84xhvyw';

afterEach(() => {
  writeStyle('look', '');
  document.head.innerHTML = '';
});

describe('the look of a page', () => {
  it('has the two modes, whoever chose which', () => {
    const css = lookCss({ ...look, radius: 4, spacing: 'wide' });
    expect(css).toMatch(/^:root\{[^}]*--accent:#0f766e;/);
    expect(css).toMatch(/prefers-color-scheme:dark[^\n]*--accent:#5eead4;/);
    expect(css).toMatch(/\[data-theme='dark'\]\{[^}]*--accent:#5eead4;/);
    expect(css).toContain('--r-md:4px');
    expect(css).toContain('--gap:20px');
    expect(gapOf(undefined)).toBe(12);
  });

  it('writes nothing that is not a color', () => {
    const evil = { ...shades, ink: 'red;}body{display:none', page: 'url(https://evil.example)' };
    const css = lookCss({ ...look, light: evil, radius: '1px;}*{color:red' as unknown as number });
    expect(css).not.toMatch(/evil|display|color:red/);
  });

  it('takes a font only from the brand', () => {
    const font = (url: string): Brand => ({ font: { url, family: "x';}" } });
    expect(fontCss(font(file), 'https://bi.example')).toContain(`url('https://bi.example${file}')`);
    expect(fontCss(font(file), '')).not.toContain("x';}");
    expect(fontCss(font("https://evil.example/a.ttf');}"), '')).toBe('');
    expect(fontCss(undefined, '')).toBe('');
  });

  it('tells the charts when it changes, and only then', () => {
    const turn = () => document.documentElement.style.getPropertyValue('--look');
    writeStyle('look', ':root{--ink:#000000}');
    const first = turn();
    writeStyle('look', ':root{--ink:#000000}');
    expect(turn()).toBe(first);
    writeStyle('look', '');
    expect(turn()).not.toBe(first);
    expect(document.getElementById('md-look')).toBeNull();
  });

  it('gives the icon of the product back', () => {
    document.head.innerHTML = '<link rel="icon" href="/favicon.svg">';
    const href = () => document.querySelector('link')?.getAttribute('href');
    showIcon({ icon: { url: file, width: 1, height: 1 } }, '');
    expect(href()).toBe(file);
    showIcon({ icon: { url: 'https://evil.example/a.svg', width: 1, height: 1 } }, '');
    expect(href()).toBe('/favicon.svg');
  });
});
