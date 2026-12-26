import { blockToRows } from '../blocks/blockToRows';
import type { Block } from '../blocks/types';
import type { OwnData } from './OwnFrame';

/** What a code gets of a card: the same rows that the reader can see and download. */
export function ownData(block: Block | undefined | null): OwnData | null {
  const table = block && blockToRows(block);
  return table ? { columns: table.headers, rows: table.rows } : null;
}

/** The cards that an author gave names to, as they are now. */
export function namedCards(
  names: Record<string, string> | undefined,
  blockOf: (widget: string) => Block | undefined | null,
): Record<string, OwnData | null> {
  return Object.fromEntries(
    Object.entries(names ?? {}).map(([name, widget]) => [name, ownData(blockOf(widget))]),
  );
}
