import type { Collection } from './types';

export interface Leaf {
  collection: Collection;
  depth: number;
}

/** What is directly in a folder, or in none. One whose folder the member may not see has none. */
export function childrenOf(all: Collection[], parent: string | null): Collection[] {
  const seen = new Set(all.map(({ ulid }) => ulid));
  return all.filter(({ parentUlid }) =>
    parent === null ? !parentUlid || !seen.has(parentUlid) : parentUlid === parent,
  );
}

/** Each folder after the one that it is in. */
export function inOrder(all: Collection[], parent: string | null = null, depth = 0): Leaf[] {
  return childrenOf(all, parent).flatMap((collection) => [
    { collection, depth },
    ...inOrder(all, collection.ulid, depth + 1),
  ]);
}

/** From the outermost folder to this one. */
export function pathTo(all: Collection[], ulid: string | null | undefined): Collection[] {
  const collection = all.find((one) => one.ulid === ulid);
  return collection ? [...pathTo(all, collection.parentUlid), collection] : [];
}
