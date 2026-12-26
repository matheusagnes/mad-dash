import type { Person } from '../api';

/** What is being typed after an @, up to the caret, or null. */
export function typedMention(text: string, caret: number): { from: number; search: string } | null {
  const match = /(?:^|\s)@([\p{L}\p{N}._-]*(?: [\p{L}\p{N}._-]+)?)$/u.exec(text.slice(0, caret));
  if (!match || match[1].length > 60) return null;
  return { from: caret - match[1].length - 1, search: match[1] };
}

export function insertMention(text: string, from: number, caret: number, person: Person) {
  const said = `@${person.name} `;
  return {
    text: text.slice(0, from) + said + text.slice(caret).replace(/^ /, ''),
    caret: from + said.length,
  };
}

/** The ones whose name is still in the text. */
export function mentionedIn(text: string, people: readonly Person[]): string[] {
  const found = people.filter(({ name }) => text.includes(`@${name}`)).map(({ ulid }) => ulid);
  return [...new Set(found)];
}

/** The text in parts, to show the names apart from the rest. */
export function withNames(
  text: string,
  people: readonly Person[],
): { text: string; isName: boolean }[] {
  // The longest first: a name may begin with another one.
  const names = people.map(({ name }) => `@${name}`).sort((a, b) => b.length - a.length);
  const parts: { text: string; isName: boolean }[] = [];
  let plain = '';
  for (let at = 0; at < text.length;) {
    const name = names.find((one) => text.startsWith(one, at));
    if (name) {
      if (plain) parts.push({ text: plain, isName: false });
      plain = '';
      parts.push({ text: name, isName: true });
      at += name.length;
    } else {
      plain += text[at];
      at += 1;
    }
  }
  if (plain) parts.push({ text: plain, isName: false });
  return parts;
}
