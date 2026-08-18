/**
 * Mounts the keyboard layer for the whole studio: one listener, one cheat
 * sheet. Rendered by StudioLayout so every authenticated screen has it and no
 * screen has two.
 */
import { useShortcuts } from '../useShortcuts';
import { ShortcutsSheet } from './ShortcutsSheet';

export function ShortcutLayer() {
  useShortcuts();
  return <ShortcutsSheet />;
}
