/**
 * The studio's keyboard layer — one declarative table, three consumers:
 * the dispatcher (useShortcuts), the cheat sheet (`?`) and the menu hints.
 *
 * Two shapes of binding:
 *   'sequence'  a Vim-ish chord — `g` then `d`. Plain letters, so they are
 *               SUPPRESSED while a text field or Monaco has focus.
 *   'combo'     a modifier binding — ⌘S / Ctrl+S. Those keep working inside
 *               editors on purpose: ⌘S in a SQL pane must save the widget,
 *               not open the browser's save dialog.
 *
 * A shortcut either NAVIGATES (`href`) or fires a page-registered ACTION
 * (`action`). Actions are late-bound because "save" means something different
 * in the dashboard editor and the widget builder — and means nothing on a
 * list page, where the binding must stay inert rather than guess.
 */
import { create } from 'zustand';

export type ShortcutGroup = 'navigate' | 'create' | 'edit' | 'help';

/** Actions a page can claim. Unclaimed = the shortcut does nothing. */
export type ShortcutActionId = 'create' | 'save' | 'publish' | 'toggleMode';

export interface ShortcutDef {
  id: string;
  group: ShortcutGroup;
  /** Key rendered in the cheat sheet; 'mod' becomes ⌘ or Ctrl. */
  keys: string[];
  kind: 'sequence' | 'combo';
  /** Route this shortcut jumps to. Mutually exclusive with `action`. */
  href?: string;
  /** Page-registered action this shortcut fires. */
  action?: ShortcutActionId;
  requiresEditor?: boolean;
  /**
   * Handled elsewhere (the command palette owns ⌘K, Radix owns Escape). Listed
   * so the cheat sheet is the complete map it claims to be, never dispatched
   * twice.
   */
  documentedOnly?: boolean;
}

/**
 * The window, in ms, a sequence stays open after its first key. Long enough
 * for a deliberate two-key chord, short enough that a stray `g` does not
 * swallow the next thing you type.
 */
export const SEQUENCE_TIMEOUT_MS = 1200;

export const SHORTCUTS: ShortcutDef[] = [
  // ---- navigate ("g" for go) ----
  {
    id: 'goDashboards',
    group: 'navigate',
    kind: 'sequence',
    keys: ['g', 'd'],
    href: '/dashboards',
  },
  { id: 'goWidgets', group: 'navigate', kind: 'sequence', keys: ['g', 'w'], href: '/widgets' },
  { id: 'goModels', group: 'navigate', kind: 'sequence', keys: ['g', 'm'], href: '/models' },
  {
    id: 'goConnections',
    group: 'navigate',
    kind: 'sequence',
    keys: ['g', 'c'],
    href: '/connections',
  },
  {
    id: 'goExplore',
    group: 'navigate',
    kind: 'sequence',
    keys: ['g', 'e'],
    href: '/explore',
    requiresEditor: true,
  },
  { id: 'goBrowse', group: 'navigate', kind: 'sequence', keys: ['g', 'b'], href: '/browse' },
  { id: 'goLineage', group: 'navigate', kind: 'sequence', keys: ['g', 'l'], href: '/linhagem' },
  { id: 'goTrash', group: 'navigate', kind: 'sequence', keys: ['g', 't'], href: '/lixeira' },
  { id: 'goSettings', group: 'navigate', kind: 'sequence', keys: ['g', 's'], href: '/settings' },
  {
    id: 'goSetup',
    group: 'navigate',
    kind: 'sequence',
    keys: ['g', 'p'],
    href: '/primeiros-passos',
    requiresEditor: true,
  },

  // ---- create ----
  { id: 'create', group: 'create', kind: 'sequence', keys: ['c'], action: 'create' },

  // ---- edit ----
  { id: 'save', group: 'edit', kind: 'combo', keys: ['mod', 's'], action: 'save' },
  { id: 'publish', group: 'edit', kind: 'combo', keys: ['mod', 'shift', 'p'], action: 'publish' },
  { id: 'toggleMode', group: 'edit', kind: 'combo', keys: ['mod', 'e'], action: 'toggleMode' },

  // ---- help / already-owned bindings ----
  { id: 'search', group: 'help', kind: 'combo', keys: ['mod', 'k'], documentedOnly: true },
  { id: 'cheatSheet', group: 'help', kind: 'sequence', keys: ['?'] },
  { id: 'escape', group: 'help', kind: 'combo', keys: ['esc'], documentedOnly: true },
];

/** Cheat-sheet order — the order a newcomer should read them in. */
export const SHORTCUT_GROUPS: ShortcutGroup[] = ['navigate', 'create', 'edit', 'help'];

export function shortcutsInGroup(group: ShortcutGroup): ShortcutDef[] {
  return SHORTCUTS.filter((shortcut) => shortcut.group === group);
}

/** Finds a binding by id — the menu hints render `keys` from this. */
export function shortcutById(id: string): ShortcutDef | undefined {
  return SHORTCUTS.find((shortcut) => shortcut.id === id);
}

/** ⌘ on Apple platforms, Ctrl everywhere else. */
export function isAppleLike(): boolean {
  if (typeof navigator === 'undefined') return false;
  return /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);
}

/** Human label for one key token, for the cheat sheet and menu hints. */
export function keyLabel(token: string, apple = isAppleLike()): string {
  switch (token) {
    case 'mod':
      return apple ? '⌘' : 'Ctrl';
    case 'shift':
      return apple ? '⇧' : 'Shift';
    case 'esc':
      return 'Esc';
    default:
      return token.length === 1 ? token.toUpperCase() : token;
  }
}

interface ShortcutState {
  /** `?` cheat-sheet overlay. */
  cheatSheetOpen: boolean;
  setCheatSheetOpen: (open: boolean) => void;
  /** Actions the CURRENT screen claimed. */
  handlers: Partial<Record<ShortcutActionId, () => void>>;
  setHandler: (id: ShortcutActionId, handler: (() => void) | null) => void;
}

export const useShortcutStore = create<ShortcutState>()((set) => ({
  cheatSheetOpen: false,
  setCheatSheetOpen: (cheatSheetOpen) => set({ cheatSheetOpen }),
  handlers: {},
  setHandler: (id, handler) =>
    set((state) => {
      const handlers = { ...state.handlers };
      if (handler === null) delete handlers[id];
      else handlers[id] = handler;
      return { handlers };
    }),
}));

/**
 * Text-entry surfaces where a bare letter belongs to the user, not to us.
 *
 * Monaco is the interesting case: its real focus target is a hidden
 * `textarea.inputarea`, but a click on the minimap or the overlay widgets
 * lands on a plain div — so the whole `.monaco-editor` subtree counts, not
 * just the tag name.
 */
export function isTypingTarget(target: EventTarget | null): boolean {
  if (target === null || typeof (target as HTMLElement).closest !== 'function') return false;

  const element = target as HTMLElement;
  const tag = element.tagName;

  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
  if (element.isContentEditable) return true;
  if (element.closest('.monaco-editor') !== null) return true;
  if (element.closest('[contenteditable="true"]') !== null) return true;
  // Radix/cmdk comboboxes render a real <input>, but a listbox row is a div
  // that still owns the keyboard while it is open.
  if (element.closest('[role="listbox"],[role="textbox"],[role="menu"]') !== null) return true;

  return false;
}
