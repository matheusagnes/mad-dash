/** What the tests of a page put in the place of the iframe. See testing.tsx. */
import { createContext, type ComponentType, type Context } from 'react';
import type { EmbeddedProps } from './Embedded';

type StandIn = Context<ComponentType<EmbeddedProps> | null>;

/** The two entries of the package, in ESM and in CommonJS, have to find the same one. */
const KEY = Symbol.for('@mad-dash/react/stand-in');

export function standIn(): StandIn {
  const shared = globalThis as { [KEY]?: StandIn };
  return (shared[KEY] ??= createContext<ComponentType<EmbeddedProps> | null>(null));
}
