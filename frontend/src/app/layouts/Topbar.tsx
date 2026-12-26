import { sessionRevision } from '@/lib/session-lifecycle';
import {
  Check,
  CircleHelp,
  Keyboard,
  Languages,
  CircleUser,
  LogOut,
  Menu,
  Monitor,
  Moon,
  Rocket,
  Search,
  Sparkles,
  Sun,
} from 'lucide-react';
import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { SUPPORTED_LOCALES, type Locale } from '@/app/i18n';
import { useUiStore, type ThemePreference } from '@/app/ui-store';
import { authApi } from '@/features/auth/api';
import { useSessionStore } from '@/features/auth/session-store';
import { CustomerSwitcher } from '@/features/customers/CustomerSwitcher';
import { useCurrentRole } from '@/features/organizations/queries';
import { MobileWorkspaceName, WorkspaceSwitcher } from '@/features/organizations/WorkspaceSwitcher';
import {
  CommandPalette,
  useCommandPaletteShortcut,
} from '@/features/search/components/CommandPalette';
import { ShortcutKeys } from '@/features/shortcuts/components/Kbd';
import { shortcutById, useShortcutStore } from '@/features/shortcuts/registry';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';

const THEME_OPTIONS: { value: ThemePreference; labelKey: string; icon: typeof Sun }[] = [
  { value: 'light', labelKey: 'common:theme.light', icon: Sun },
  { value: 'dark', labelKey: 'common:theme.dark', icon: Moon },
  { value: 'system', labelKey: 'common:theme.system', icon: Monitor },
];

const LOCALE_LABEL_KEYS: Record<Locale, string> = {
  'pt-BR': 'common:language.ptBR',
  en: 'common:language.en',
  es: 'common:language.es',
};

const CHEAT_SHEET = shortcutById('cheatSheet');
const SEARCH_SHORTCUT = shortcutById('search');

export function Topbar() {
  const { t } = useTranslation();
  const { role } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const navigate = useNavigate();
  const setCheatSheetOpen = useShortcutStore((state) => state.setCheatSheetOpen);
  const theme = useUiStore((state) => state.theme);
  const setTheme = useUiStore((state) => state.setTheme);
  const locale = useUiStore((state) => state.locale);
  const setLocale = useUiStore((state) => state.setLocale);
  const assistantOpen = useUiStore((state) => state.assistantOpen);
  const toggleAssistant = useUiStore((state) => state.toggleAssistant);
  const setMobileNavOpen = useUiStore((state) => state.setMobileNavOpen);
  const user = useSessionStore((state) => state.user);
  const clearSession = useSessionStore((state) => state.clearSession);

  // The palette is mounted once, here: the topbar is the only chrome that
  // renders on every studio screen.
  const [paletteOpen, setPaletteOpen] = useState(false);
  useCommandPaletteShortcut(useCallback(() => setPaletteOpen(true), []));

  const ThemeIcon = THEME_OPTIONS.find((option) => option.value === theme)?.icon ?? Monitor;

  const handleLogout = async () => {
    const revision = sessionRevision();
    try {
      await authApi.logout();
    } catch {
      // Session may already be invalid server-side — clearing locally anyway.
    } finally {
      if (sessionRevision() === revision) clearSession();
    }
  };

  return (
    <header className="shrink-0 bg-card">
      <div className="flex h-14 items-center justify-end gap-1 border-b border-border px-2 sm:px-4">
        {/* The sidebar's stand-in below `lg`. It follows the skip link
          on a phone, so navigation remains one tap
          away from the top-left corner. */}
        <Button
          variant="ghost"
          size="icon"
          className="h-11 w-11 shrink-0 lg:hidden"
          aria-label={t('mobile:nav.open')}
          onClick={() => setMobileNavOpen(true)}
        >
          <Menu className="h-5 w-5" />
        </Button>

        {/* Search collapses to its icon, never disappears: the palette is the
          only way to reach most of the studio from a narrow screen. */}
        <WorkspaceSwitcher />
        <CustomerSwitcher />
        <Button
          variant="ghost"
          className="mr-auto h-11 min-w-11 gap-2 px-2 text-muted-foreground"
          aria-label={t('common:palette.open')}
          onClick={() => setPaletteOpen(true)}
        >
          <Search className="h-4 w-4" />
          <span className="hidden text-sm font-normal sm:inline">{t('common:palette.open')}</span>
          <kbd className="hidden rounded border border-border px-1.5 py-0.5 font-mono text-[10px] sm:inline">
            {t('common:palette.shortcut')}
          </kbd>
        </Button>

        <CommandPalette open={paletteOpen} onOpenChange={setPaletteOpen} />

        {canEdit && !user?.demo && (
          <Button
            variant="ghost"
            size="icon"
            className="h-11 w-11"
            aria-label={t('assistant:toggle')}
            aria-pressed={assistantOpen}
            onClick={toggleAssistant}
          >
            <Sparkles className={assistantOpen ? 'h-4 w-4 text-primary' : 'h-4 w-4'} />
          </Button>
        )}

        {/* Help. The one place that is always one click away from "what is this
          product asking me to do?" — the setup checklist and the complete
          keyboard map, each with its own shortcut spelled out. */}
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon" className="h-11 w-11" aria-label={t('help:menu')}>
              <CircleHelp className="h-4 w-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="min-w-[15rem]">
            <DropdownMenuLabel>{t('help:menu')}</DropdownMenuLabel>
            {canEdit && (
              <DropdownMenuItem onSelect={() => void navigate('/primeiros-passos')}>
                <Rocket className="h-4 w-4" />
                <span className="flex-1">{t('onboarding:nav')}</span>
              </DropdownMenuItem>
            )}
            <DropdownMenuItem onSelect={() => setCheatSheetOpen(true)}>
              <Keyboard className="h-4 w-4" />
              <span className="flex-1">{t('shortcuts:open')}</span>
              {CHEAT_SHEET && <ShortcutKeys shortcut={CHEAT_SHEET} />}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={() => setPaletteOpen(true)}>
              <Search className="h-4 w-4" />
              <span className="flex-1">{t('common:palette.open')}</span>
              {SEARCH_SHORTCUT && <ShortcutKeys shortcut={SEARCH_SHORTCUT} />}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>

        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              className="h-11 w-11"
              aria-label={t('common:theme.label')}
            >
              <ThemeIcon className="h-4 w-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuLabel>{t('common:theme.label')}</DropdownMenuLabel>
            {THEME_OPTIONS.map(({ value, labelKey, icon: Icon }) => (
              <DropdownMenuItem key={value} onSelect={() => setTheme(value)}>
                <Icon className="h-4 w-4" />
                <span className="flex-1">{t(labelKey)}</span>
                {theme === value && <Check className="h-4 w-4" />}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>

        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              className="h-11 w-11"
              aria-label={t('common:language.label')}
            >
              <Languages className="h-4 w-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuLabel>{t('common:language.label')}</DropdownMenuLabel>
            {SUPPORTED_LOCALES.map((value) => (
              <DropdownMenuItem key={value} onSelect={() => setLocale(value)}>
                <span className="flex-1">{t(LOCALE_LABEL_KEYS[value])}</span>
                {locale === value && <Check className="h-4 w-4" />}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>

        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="ghost"
              className="h-11 gap-2 px-2"
              aria-label={t('common:user.profile')}
            >
              <span className="flex h-7 w-7 items-center justify-center rounded-full bg-primary/15 text-xs font-bold text-foreground">
                {(user?.name ?? '?').slice(0, 1).toUpperCase()}
              </span>
              <span className="hidden max-w-[10rem] truncate text-sm sm:inline">{user?.name}</span>
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="min-w-[12rem]">
            <DropdownMenuLabel className="font-normal">
              <span className="block truncate text-sm font-semibold text-foreground">
                {user?.name}
              </span>
              <span className="block truncate text-xs text-muted-foreground">{user?.email}</span>
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            {!user?.demo && (
              <DropdownMenuItem onSelect={() => void navigate('/settings/account')}>
                <CircleUser className="h-4 w-4" />
                {t('common:user.account')}
              </DropdownMenuItem>
            )}
            <DropdownMenuItem onSelect={() => void handleLogout()}>
              <LogOut className="h-4 w-4" />
              {t('common:user.logout')}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <MobileWorkspaceName />
    </header>
  );
}
