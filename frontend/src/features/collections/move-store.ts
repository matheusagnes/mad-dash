import { create } from 'zustand';
import type { FiledItem } from './types';

/** What somebody chose to move. The dialog is one for the whole studio: the menus that open it
 *  are gone when it shows. */
interface Moving {
  items: FiledItem[];
  /** The folder that they are in. Undefined when they are in several. */
  from?: string | null;
  onDone?: () => void;
}

export const useMoving = create<{ moving: Moving | null }>(() => ({ moving: null }));

export const moveItems = (items: FiledItem[], from?: string | null, onDone?: () => void) =>
  useMoving.setState({ moving: { items, from, onDone } });
