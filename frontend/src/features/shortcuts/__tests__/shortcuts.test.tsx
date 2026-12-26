/**
 * The keyboard layer.
 *
 * The two properties that matter most are negative ones: a bare letter must
 * NEVER act while the user is typing (a plain input, a textarea, or Monaco's
 * hidden textarea inside `.monaco-editor`), and a shortcut bound to an action
 * no screen claimed must do nothing at all rather than guess.
 *
 * Keys are delivered with `fireEvent.keyDown` rather than `userEvent`: the
 * subject here is ONE window-level listener, and dispatching straight at the
 * element that owns focus is both the closest thing to what the browser does
 * and the only way to assert the "while typing" cases without a real caret.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { useCurrentRole } from '@/features/organizations/queries';
import { ShortcutLayer } from '../components/ShortcutLayer';
import { SHORTCUTS, isTypingTarget, keyLabel, useShortcutStore } from '../registry';
import { useShortcutAction } from '../useShortcuts';

vi.mock('@/features/organizations/queries', () => ({ useCurrentRole: vi.fn() }));

// Radix dialog needs both in jsdom.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;
Element.prototype.scrollIntoView ??= function scrollIntoView() {};

function Probe() {
  const location = useLocation();
  return <span data-testid="path">{location.pathname}</span>;
}

/** The layer plus a location readout and whatever extra chrome a test needs. */
function renderLayer(extra?: ReactNode, route = '/dashboards') {
  return render(
    <MemoryRouter initialEntries={[route]}>
      <ShortcutLayer />
      <Routes>
        <Route path="*" element={<Probe />} />
      </Routes>
      {extra}
    </MemoryRouter>,
  );
}

/** One keystroke, delivered at `target` (defaults to the document body). */
function press(key: string, init: Partial<KeyboardEventInit> = {}, target?: Element) {
  fireEvent.keyDown(target ?? document.body, { key, ...init });
}

/** ⌘/Ctrl chord — the layer resolves the platform modifier itself. */
function pressMod(key: string, init: Partial<KeyboardEventInit> = {}, target?: Element) {
  fireEvent.keyDown(target ?? document.body, { key, metaKey: true, ctrlKey: true, ...init });
}

const path = () => screen.getByTestId('path').textContent;

beforeEach(async () => {
  vi.mocked(useCurrentRole).mockReturnValue({
    role: 'editor',
    isAdmin: false,
    can: () => false,
    isPending: false,
  });
  useShortcutStore.setState({ cheatSheetOpen: false, handlers: {} });
  if (i18n.language !== 'pt-BR') await i18n.changeLanguage('pt-BR');
});

afterEach(() => {
  useShortcutStore.setState({ cheatSheetOpen: false, handlers: {} });
});

describe('isTypingTarget', () => {
  it('claims the surfaces where a bare letter belongs to the user', () => {
    expect(isTypingTarget(document.createElement('input'))).toBe(true);
    expect(isTypingTarget(document.createElement('textarea'))).toBe(true);
    expect(isTypingTarget(document.createElement('select'))).toBe(true);
    expect(isTypingTarget(document.createElement('div'))).toBe(false);
    expect(isTypingTarget(null)).toBe(false);
  });

  it('claims Monaco through its whole subtree, not just its hidden textarea', () => {
    const editor = document.createElement('div');
    editor.className = 'monaco-editor';
    const inner = document.createElement('div');
    inner.className = 'view-lines';
    editor.append(inner);
    document.body.append(editor);

    expect(isTypingTarget(inner)).toBe(true);
    expect(isTypingTarget(editor)).toBe(true);

    editor.remove();
  });

  it('claims a contenteditable region', () => {
    const div = document.createElement('div');
    div.setAttribute('contenteditable', 'true');
    document.body.append(div);
    expect(isTypingTarget(div)).toBe(true);
    div.remove();
  });
});

describe('sequence shortcuts', () => {
  it('keeps reader destinations available without dispatching creation-page shortcuts', () => {
    vi.mocked(useCurrentRole).mockReturnValue({
      role: 'viewer',
      isAdmin: false,
      can: () => false,
      isPending: false,
    });
    renderLayer(undefined, '/widgets');
    press('g');
    press('e');
    expect(path()).toBe('/explore');
    press('g');
    press('p');
    expect(path()).toBe('/explore');
    press('g');
    press('m');
    expect(path()).toBe('/models');
    press('?');
    expect(screen.getByText(i18n.t('shortcuts:items.goExplore'))).toBeInTheDocument();
    expect(screen.queryByText(i18n.t('shortcuts:items.goSetup'))).not.toBeInTheDocument();
  });
  it('navigates on g then d', () => {
    renderLayer(undefined, '/widgets');

    press('g');
    press('d');

    expect(path()).toBe('/dashboards');
  });

  it('covers every navigation destination it documents', () => {
    for (const shortcut of SHORTCUTS.filter((s) => s.href !== undefined)) {
      const view = renderLayer(undefined, '/settings');
      for (const key of shortcut.keys) press(key);
      expect(path(), shortcut.id).toBe(shortcut.href);
      view.unmount();
    }
  });

  it('ignores a lone prefix key', () => {
    renderLayer(undefined, '/widgets');
    press('g');
    expect(path()).toBe('/widgets');
  });

  it('forgets a stale prefix once the chord window closes', () => {
    vi.useFakeTimers();
    try {
      renderLayer(undefined, '/widgets');

      press('g');
      vi.advanceTimersByTime(2000);
      press('d');

      expect(path()).toBe('/widgets');
    } finally {
      vi.useRealTimers();
    }
  });

  it('drops the prefix when the second key completes nothing', () => {
    renderLayer(undefined, '/widgets');

    press('g');
    press('q'); // not a chord
    press('d'); // must NOT complete "g d"

    expect(path()).toBe('/widgets');
  });

  it('does nothing while typing in an input', () => {
    renderLayer(<input aria-label="filtro" />, '/widgets');
    const input = screen.getByLabelText('filtro');

    press('g', {}, input);
    press('d', {}, input);

    expect(path()).toBe('/widgets');
  });

  it('does nothing while typing inside Monaco', () => {
    renderLayer(
      <div className="monaco-editor">
        <textarea aria-label="sql" className="inputarea" />
      </div>,
      '/widgets',
    );
    const editor = screen.getByLabelText('sql');

    press('g', {}, editor);
    press('d', {}, editor);

    expect(path()).toBe('/widgets');
  });

  it('opens the cheat sheet on ?', () => {
    renderLayer();
    press('?');
    expect(useShortcutStore.getState().cheatSheetOpen).toBe(true);
  });

  it('does not open the cheat sheet from inside a text field', () => {
    renderLayer(<input aria-label="filtro" />);
    press('?', {}, screen.getByLabelText('filtro'));
    expect(useShortcutStore.getState().cheatSheetOpen).toBe(false);
  });

  it('leaves a letter alone when a modifier is held', () => {
    renderLayer(undefined, '/widgets');
    press('g', { metaKey: true });
    press('d');
    expect(path()).toBe('/widgets');
  });
});

describe('action shortcuts', () => {
  function Claimer({ fn, enabled = true }: { fn: () => void; enabled?: boolean }) {
    useShortcutAction('save', fn, enabled);
    return null;
  }

  it('fires ⌘S only once a screen has claimed it', () => {
    const save = vi.fn();

    const view = renderLayer();
    pressMod('s');
    expect(save).not.toHaveBeenCalled();
    view.unmount();

    renderLayer(<Claimer fn={save} />);
    pressMod('s');
    expect(save).toHaveBeenCalledTimes(1);
  });

  it('keeps working inside a text field — ⌘S in a SQL pane must save', () => {
    const save = vi.fn();
    renderLayer(
      <>
        <Claimer fn={save} />
        <div className="monaco-editor">
          <textarea aria-label="sql" />
        </div>
      </>,
    );

    pressMod('s', {}, screen.getByLabelText('sql'));

    expect(save).toHaveBeenCalledTimes(1);
  });

  it('hands the binding back when the screen unmounts', () => {
    const save = vi.fn();
    renderLayer(<Claimer fn={save} />).unmount();

    renderLayer();
    pressMod('s');

    expect(save).not.toHaveBeenCalled();
    expect(useShortcutStore.getState().handlers.save).toBeUndefined();
  });

  it('respects `enabled: false` instead of registering a no-op', () => {
    const save = vi.fn();
    renderLayer(<Claimer fn={save} enabled={false} />);

    pressMod('s');

    expect(save).not.toHaveBeenCalled();
    expect(useShortcutStore.getState().handlers.save).toBeUndefined();
  });

  it('does not confuse ⌘⇧P with ⌘P', () => {
    const publish = vi.fn();

    function PublishClaimer() {
      useShortcutAction('publish', publish);
      return null;
    }

    renderLayer(<PublishClaimer />);

    pressMod('p');
    expect(publish).not.toHaveBeenCalled();

    pressMod('p', { shiftKey: true });
    expect(publish).toHaveBeenCalledTimes(1);
  });

  it('never dispatches ⌘K itself — the palette owns it', () => {
    const save = vi.fn();
    renderLayer(<Claimer fn={save} />);
    pressMod('k');
    expect(save).not.toHaveBeenCalled();
  });
});

describe('the cheat sheet', () => {
  it('lists every documented binding, grouped, with its keys', async () => {
    renderLayer();
    press('?');

    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent('Atalhos do teclado');

    for (const shortcut of SHORTCUTS) {
      expect(dialog).toHaveTextContent(i18n.t(`shortcuts:items.${shortcut.id}`));
    }
    for (const group of ['Navegar', 'Criar', 'Editar e publicar', 'Ajuda']) {
      expect(dialog).toHaveTextContent(group);
    }
    // The chord itself is spelled out, not just named.
    expect(dialog.querySelectorAll('kbd').length).toBeGreaterThanOrEqual(SHORTCUTS.length);
  });

  it('says whether a screen-specific binding works HERE', async () => {
    function SaveClaimer() {
      useShortcutAction('save', () => {});
      return null;
    }

    renderLayer(<SaveClaimer />);
    press('?');

    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent('vale nesta tela');
    // …and the ones nobody claimed are marked as contextual, not broken.
    expect(dialog).toHaveTextContent('depende da tela');
  });

  it('closes on Escape', async () => {
    renderLayer();
    press('?');
    await screen.findByRole('dialog');

    fireEvent.keyDown(document.body, { key: 'Escape' });

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(useShortcutStore.getState().cheatSheetOpen).toBe(false);
  });
});

describe('keyLabel', () => {
  it('spells the platform modifier both ways', () => {
    expect(keyLabel('mod', true)).toBe('⌘');
    expect(keyLabel('mod', false)).toBe('Ctrl');
    expect(keyLabel('shift', false)).toBe('Shift');
    expect(keyLabel('esc')).toBe('Esc');
    expect(keyLabel('d')).toBe('D');
  });
});

describe('the registry itself', () => {
  it('never ships two bindings on the same chord', () => {
    const seen = new Map<string, string>();
    for (const shortcut of SHORTCUTS) {
      const chord = `${shortcut.kind}:${shortcut.keys.join('+')}`;
      expect(seen.has(chord), `${chord} is claimed twice`).toBe(false);
      seen.set(chord, shortcut.id);
    }
  });

  it('gives every binding a label in all three locales', async () => {
    for (const locale of ['pt-BR', 'en', 'es', 'fr'] as const) {
      await i18n.changeLanguage(locale);
      for (const shortcut of SHORTCUTS) {
        const key = `shortcuts:items.${shortcut.id}`;
        expect(i18n.t(key), `${key} missing in ${locale}`).not.toBe(key);
      }
    }
    await i18n.changeLanguage('pt-BR');
  });

  it('binds each shortcut to exactly one of href / action / the sheet', () => {
    for (const shortcut of SHORTCUTS) {
      if (shortcut.documentedOnly === true || shortcut.id === 'cheatSheet') continue;
      const bound = [shortcut.href, shortcut.action].filter((x) => x !== undefined);
      expect(bound, shortcut.id).toHaveLength(1);
    }
  });
});
