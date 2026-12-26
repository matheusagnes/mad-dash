/** Settings › Appearance › Themes: looks with a name, for dashboards and embeds. */
import { Pencil, Plus, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import type { Theme } from './api';
import { problemOf } from './problem';
import { useDeleteTheme, useThemes } from './queries';
import { ThemeDialog } from './ThemeDialog';
import { ThemeSample } from './ThemeSample';

export function ThemesPanel() {
  const { t } = useTranslation('brand');
  const themes = useThemes();
  const remove = useDeleteTheme();
  const [open, setOpen] = useState<Theme | 'new' | null>(null);
  const [leaving, setLeaving] = useState<Theme | null>(null);

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-64">
          <h3 className="text-base font-semibold text-foreground">{t('themes.title')}</h3>
          <p className="text-sm text-muted-foreground">{t('themes.subtitle')}</p>
        </div>
        <Button size="sm" onClick={() => setOpen('new')}>
          <Plus aria-hidden className="h-4 w-4" /> {t('themes.new')}
        </Button>
      </header>
      {themes.isPending ? (
        <Skeleton className="h-24 w-full" />
      ) : themes.isError ? (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
          {t('themes.failed')}
          <Button variant="outline" size="sm" onClick={() => void themes.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      ) : themes.data.length === 0 ? (
        <p className="rounded-lg border border-dashed border-border p-6 text-center text-sm text-muted-foreground">
          {t('themes.empty')}
        </p>
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {themes.data.map((theme) => (
            <li key={theme.ulid} className="flex flex-wrap items-center gap-3 p-4">
              <span className="min-w-0 flex-1 basis-32 break-words text-sm font-medium">
                {theme.name}
              </span>
              <span className="flex gap-2" aria-hidden="true">
                {theme.theme.mode !== 'dark' && <ThemeSample shades={theme.look.light} small />}
                {theme.theme.mode !== 'light' && <ThemeSample shades={theme.look.dark} small />}
              </span>
              <div className="flex gap-1">
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={t('themes.edit', { name: theme.name })}
                  onClick={() => setOpen(theme)}
                >
                  <Pencil aria-hidden className="h-4 w-4" />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={t('themes.remove', { name: theme.name })}
                  onClick={() => setLeaving(theme)}
                >
                  <Trash2 aria-hidden className="h-4 w-4" />
                </Button>
              </div>
            </li>
          ))}
        </ul>
      )}

      {open !== null && (
        <ThemeDialog theme={open === 'new' ? undefined : open} onClose={() => setOpen(null)} />
      )}

      <AlertDialog open={leaving !== null} onOpenChange={(isOpen) => !isOpen && setLeaving(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('themes.remove', { name: leaving?.name })}</AlertDialogTitle>
            <AlertDialogDescription>{t('themes.removeHint')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (!leaving) return;
                remove.mutate(leaving.ulid, {
                  onError: (error) => toast.error(problemOf(error, t)),
                });
              }}
            >
              {t('themes.confirmRemove')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}
