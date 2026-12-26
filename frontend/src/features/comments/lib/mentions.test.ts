import { expect, it } from 'vitest';
import { insertMention, mentionedIn, typedMention, withNames } from './mentions';

const ana = { ulid: '1', name: 'Ana' };
const anaLima = { ulid: '2', name: 'Ana Lima' };

it('finds what is typed after an @', () => {
  expect(typedMention('Oi @', 4)).toEqual({ from: 3, search: '' });
  expect(typedMention('Oi @Jo', 6)).toEqual({ from: 3, search: 'Jo' });
  expect(typedMention('@Ana Li', 7)).toEqual({ from: 0, search: 'Ana Li' });
  expect(typedMention('ana@example.com', 15)).toBeNull();
  expect(typedMention('@Ana Lima veja', 14)).toBeNull();
  expect(typedMention('Oi @Jo e mais', 6)).toEqual({ from: 3, search: 'Jo' });
});

it('puts the name where it was typed, and tells who stayed', () => {
  const written = insertMention('Oi @Li veja', 3, 6, anaLima);
  expect(written).toEqual({ text: 'Oi @Ana Lima veja', caret: 13 });
  expect(mentionedIn(written.text, [anaLima, anaLima])).toEqual(['2']);
  expect(mentionedIn('Oi', [anaLima])).toEqual([]);
});

it('shows the longest name', () => {
  expect(withNames('Oi @Ana Lima e @Ana', [ana, anaLima])).toEqual([
    { text: 'Oi ', isName: false },
    { text: '@Ana Lima', isName: true },
    { text: ' e ', isName: false },
    { text: '@Ana', isName: true },
  ]);
  expect(withNames('<b>@Bia</b>', [ana])).toEqual([{ text: '<b>@Bia</b>', isName: false }]);
});
