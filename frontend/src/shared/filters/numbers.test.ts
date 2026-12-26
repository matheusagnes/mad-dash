import { expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { readMarkdown } from '../notes/read';
import { fillAddress, fillWith } from './filters';

const say = (figures?: Record<string, string>) => fillWith([], {}, i18n, '2026-12-26', figures);

it('tells a number, that there is none, or that it is on its way', () => {
  const text = 'Foi {{ vendas.s1.total }}';
  expect(say({ 'vendas.s1.total': 'R$ 30,00' })(text)).toBe('Foi R$ 30,00');
  expect(say({})(text)).toBe('Foi —');
  expect(say()(text)).toBe('Foi …');
});

it('never lets a value be a style, a link or HTML', () => {
  const figures = { 'v.s1.name': '**x** [a](https://b.example) <b>' };
  expect(readMarkdown('_{{v.s1.name}}_', say(figures))).toEqual([
    { kind: 'text', runs: [{ text: figures['v.s1.name'], italic: true }] },
  ]);
  expect(fillAddress('https://a.example/{{v.s1.name}}', [], {})).toBe('https://a.example/');
});
