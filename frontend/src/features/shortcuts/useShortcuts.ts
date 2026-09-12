/**
 * The one global keydown listener the studio installs.
 *
 * Rules it enforces, in order:
 *   1. a bare letter typed into an input / textarea / Monaco belongs to the
 *      user — sequences never fire there (modifier combos still do, because
 *      ⌘S inside a SQL editor is exactly where you want it);
 *   2. a modifier combo matches on `key` plus the platform mod, so ⌘S and
 *      Ctrl+S are one binding rather than two;
 *   3. a sequence key opens a short window (SEQUENCE_TIMEOUT_MS) during which
 *      the next key completes the chord; anything else closes it;
 *   4. a shortcut bound to an ACTION no page claimed does nothing at all —
 *      no navigation, no preventDefault, no swallowed browser binding.
 */
import { useCallback, useEffect, useRef } from 'react';
import { useNavigate } from 'react-router';
import {
  SEQUENCE_TIMEOUT_MS,
  SHORTCUTS,
  isAppleLike,
  isTypingTarget,
  useShortcutStore,
  type ShortcutActionId,
  type ShortcutDef,
} from './registry';

function hasMod(event: KeyboardEvent): boolean {
  return isAppleLike() ? event.metaKey : event.ctrlKey;
}

/** True when `event` is exactly the combo `shortcut` describes. */
export function matchesCombo(event: KeyboardEvent, shortcut: ShortcutDef): boolean {
  if (shortcut.kind !== 'combo' || shortcut.documentedOnly === true) return false;

  const wantsMod = shortcut.keys.includes('mod');
  const wantsShift = shortcut.keys.includes('shift');
  const letter = shortcut.keys[shortcut.keys.length - 1];

  if (wantsMod !== hasMod(event)) return false;
  if (wantsShift !== event.shiftKey) return false;
  if (event.altKey) return false;

  return event.key.toLowerCase() === letter;
}

/** True when `key` (a single character) completes `shortcut`'s sequence. */
function completesSequence(shortcut: ShortcutDef, pending: string | null, key: string): boolean {
  if (shortcut.kind !== 'sequence' || shortcut.documentedOnly === true) return false;
  if (shortcut.keys.length === 1) return pending === null && shortcut.keys[0] === key;
  return pending === shortcut.keys[0] && shortcut.keys[1] === key;
}

/** Keys that open a two-step chord — used to decide whether to arm the window. */
function isSequencePrefix(key: string): boolean {
  return SHORTCUTS.some(
    (shortcut) =>
      shortcut.kind === 'sequence' && shortcut.keys.length === 2 && shortcut.keys[0] === key,
  );
}

/**
 * Installs the layer. Mounted exactly once, by the studio shell.
 *
 * `onAction` is optional and only used by tests; production dispatch goes
 * through the store's handler map so any screen can claim a binding.
 */
export function useShortcuts(canEdit = true): void {
  const navigate = useNavigate();
  const setCheatSheetOpen = useShortcutStore((state) => state.setCheatSheetOpen);

  // The pending chord prefix lives in a ref: it changes on nearly every
  // keystroke and must never cost the app a render.
  const pending = useRef<string | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);

  const clearPending = useCallback(() => {
    pending.current = null;
    if (timer.current !== null) {
      clearTimeout(timer.current);
      timer.current = null;
    }
  }, []);

  const run = useCallback(
    (shortcut: ShortcutDef): boolean => {
      if (shortcut.requiresEditor && !canEdit) return false;
      if (shortcut.id === 'cheatSheet') {
        setCheatSheetOpen(true);
        return true;
      }

      if (shortcut.href !== undefined) {
        void navigate(shortcut.href);
        return true;
      }

      if (shortcut.action !== undefined) {
        const handler = useShortcutStore.getState().handlers[shortcut.action];
        if (handler === undefined) return false;
        handler();
        return true;
      }

      return false;
    },
    [navigate, setCheatSheetOpen, canEdit],
  );

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented) return;

      // Modifier combos first: they are allowed everywhere, including inside
      // editors, so they must not be gated by the typing check below.
      for (const shortcut of SHORTCUTS) {
        if (!matchesCombo(event, shortcut)) continue;
        if (run(shortcut)) {
          event.preventDefault();
          clearPending();
        }
        return;
      }

      // From here on it is a bare key — the user's, if they are typing.
      if (event.metaKey || event.ctrlKey || event.altKey) {
        clearPending();
        return;
      }
      if (isTypingTarget(event.target)) {
        clearPending();
        return;
      }

      const key = event.key.length === 1 ? event.key.toLowerCase() : event.key;
      const prefix = pending.current;

      for (const shortcut of SHORTCUTS) {
        if (!completesSequence(shortcut, prefix, key)) continue;
        clearPending();
        if (run(shortcut)) event.preventDefault();
        return;
      }

      // `?` is Shift+/ on most layouts — matched above by its literal key.
      if (prefix === null && isSequencePrefix(key)) {
        pending.current = key;
        timer.current = setTimeout(() => {
          pending.current = null;
          timer.current = null;
        }, SEQUENCE_TIMEOUT_MS);
        return;
      }

      clearPending();
    };

    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('keydown', onKeyDown);
      if (timer.current !== null) clearTimeout(timer.current);
    };
  }, [clearPending, run]);
}

/**
 * Claims one action for as long as the calling screen is mounted.
 *
 * `enabled` exists so a page can hand the binding back while it is loading or
 * read-only, instead of registering a handler that would silently do nothing.
 */
export function useShortcutAction(
  id: ShortcutActionId,
  handler: (() => void) | undefined,
  enabled = true,
): void {
  const setHandler = useShortcutStore((state) => state.setHandler);

  // The handler identity changes every render on most pages; the ref keeps
  // the registration effect from re-running (and re-rendering the cheat
  // sheet) for it. Written in a commit effect, never during render.
  const latest = useRef(handler);
  useEffect(() => {
    latest.current = handler;
  });

  const active = enabled && handler !== undefined;

  useEffect(() => {
    if (!active) return;
    setHandler(id, () => latest.current?.());
    return () => setHandler(id, null);
  }, [active, id, setHandler]);
}
