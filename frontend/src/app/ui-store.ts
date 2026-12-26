import { useEffect } from 'react';
import { create } from 'zustand';
import { persist } from 'zustand/middleware';
import i18n, { type Locale } from '@/app/i18n';

export type ThemePreference = 'light' | 'dark' | 'system';

/**
 * Assistant dock width bounds (px). The lower bound is where the composer and
 * the tool chips stop fitting; the upper one keeps the dock from eating the
 * canvas it is supposed to be helping with.
 */
export const ASSISTANT_WIDTH_MIN = 280;
export const ASSISTANT_WIDTH_MAX = 640;
export const ASSISTANT_WIDTH_DEFAULT = 320;

/** Bounds any candidate width (drag deltas, a hand-edited localStorage value). */
export function clampAssistantWidth(width: number): number {
  if (!Number.isFinite(width)) return ASSISTANT_WIDTH_DEFAULT;
  return Math.min(ASSISTANT_WIDTH_MAX, Math.max(ASSISTANT_WIDTH_MIN, Math.round(width)));
}

interface UiState {
  theme: ThemePreference;
  sidebarCollapsed: boolean;
  locale: Locale;
  /**
   * Navigation drawer, the sidebar's shape below the desktop breakpoint.
   * Deliberately NOT persisted: an overlay that survives a reload would
   * greet the user with a menu they never asked for.
   */
  mobileNavOpen: boolean;
  /** A dashboard has the whole screen, without menus. Not persisted either. */
  presenting: boolean;
  /** AI assistant dock (right rail of the StudioLayout) — persisted. */
  assistantOpen: boolean;
  /** Dock width in px — persisted, clamped to [MIN, MAX]. */
  assistantWidth: number;
  setTheme: (theme: ThemePreference) => void;
  toggleSidebar: () => void;
  setSidebarCollapsed: (collapsed: boolean) => void;
  setMobileNavOpen: (open: boolean) => void;
  setPresenting: (presenting: boolean) => void;
  setLocale: (locale: Locale) => void;
  toggleAssistant: () => void;
  setAssistantOpen: (open: boolean) => void;
  setAssistantWidth: (width: number) => void;
  resetAssistantWidth: () => void;
}

function prefersDark(): boolean {
  return window.matchMedia('(prefers-color-scheme: dark)').matches;
}

/**
 * Writes BOTH theme signals on <html>: the `dark` class (Tailwind darkMode)
 * and `data-theme` (watched by chart theming via getComputedStyle +
 * MutationObserver, and by the embed bridge later).
 */
export function applyTheme(theme: ThemePreference): void {
  const dark = theme === 'dark' || (theme === 'system' && prefersDark());
  const root = document.documentElement;
  root.classList.toggle('dark', dark);
  root.dataset.theme = dark ? 'dark' : 'light';
}

/** The light or dark colors that an address asks for, while its page is open. */
export function useAskedTheme(theme: 'light' | 'dark' | null) {
  useEffect(() => {
    if (!theme) return;
    applyTheme(theme);
    return () => applyTheme(useUiStore.getState().theme);
  }, [theme]);
}

export const useUiStore = create<UiState>()(
  persist(
    (set) => ({
      theme: 'system',
      sidebarCollapsed: false,
      mobileNavOpen: false,
      presenting: false,
      locale: 'pt-BR',
      assistantOpen: false,
      assistantWidth: ASSISTANT_WIDTH_DEFAULT,

      setTheme: (theme) => {
        set({ theme });
        applyTheme(theme);
      },
      toggleSidebar: () => set((state) => ({ sidebarCollapsed: !state.sidebarCollapsed })),
      setSidebarCollapsed: (sidebarCollapsed) => set({ sidebarCollapsed }),
      setMobileNavOpen: (mobileNavOpen) => set({ mobileNavOpen }),
      setPresenting: (presenting) => set({ presenting }),
      setLocale: (locale) => {
        set({ locale });
        void i18n.changeLanguage(locale);
      },
      toggleAssistant: () => set((state) => ({ assistantOpen: !state.assistantOpen })),
      setAssistantOpen: (assistantOpen) => set({ assistantOpen }),
      setAssistantWidth: (width) => set({ assistantWidth: clampAssistantWidth(width) }),
      resetAssistantWidth: () => set({ assistantWidth: ASSISTANT_WIDTH_DEFAULT }),
    }),
    {
      name: 'md.ui',
      partialize: (state) => ({
        theme: state.theme,
        sidebarCollapsed: state.sidebarCollapsed,
        locale: state.locale,
        assistantOpen: state.assistantOpen,
        assistantWidth: state.assistantWidth,
      }),
      // A width persisted by an older/edited bundle is re-clamped on read, so
      // the dock can never rehydrate at 4px or 4000px.
      merge: (persisted, current) => {
        const state = { ...current, ...(persisted as Partial<UiState> | undefined) };
        return { ...state, assistantWidth: clampAssistantWidth(state.assistantWidth) };
      },
    },
  ),
);

// localStorage rehydration is synchronous, so the persisted preferences are
// already in the store here: apply the theme before first paint and keep
// following the OS while in `system` mode.
if (typeof window !== 'undefined') {
  applyTheme(useUiStore.getState().theme);
  const storedLocale = useUiStore.getState().locale;
  if (i18n.language !== storedLocale) void i18n.changeLanguage(storedLocale);
  window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
    if (useUiStore.getState().theme === 'system') applyTheme('system');
  });
}
