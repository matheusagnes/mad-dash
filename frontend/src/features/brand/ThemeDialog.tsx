/** The colors, corners and spacing of a theme, with what the server makes of them. */
import { Plus, Trash2 } from 'lucide-react';
import { type FormEvent, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { PALETTE_SIZE } from '@/shared/blocks/palette';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs';
import type { Theme, ThemeBody, ThemeColors } from './api';
import { ColorField } from './ColorField';
import { problemOf, tellProblem } from './problem';
import { useSaveTheme, useThemeCheck } from './queries';
import { ThemeSample } from './ThemeSample';

const MODES = ['auto', 'light', 'dark'] as const;
const SPACINGS = ['compact', 'normal', 'wide'] as const;
const PARTS = ['accent', 'page', 'card', 'text'] as const;
const STARTERS = {
  light: { accent: '#1e55e8', page: '#f3f5f9', card: '#ffffff', text: '#1c2433' },
  dark: { accent: '#7aa2ff', page: '#0f1420', card: '#151b28', text: '#e6eaf2' },
};
const CHART_STARTERS = ['#2563eb', '#c2410c', '#0f766e', '#9333ea', '#be123c', '#4d7c0f'];

export function ThemeDialog({ theme, onClose }: { theme?: Theme; onClose: () => void }) {
  const { t } = useTranslation('brand');
  const id = useId();
  const [name, setName] = useState(theme?.name ?? '');
  const [body, setBody] = useState<ThemeBody>(
    theme?.theme ?? { mode: 'auto', light: {}, dark: {}, spacing: 'normal' },
  );
  const check = useThemeCheck(body);
  const save = useSaveTheme();
  const problems = check.data?.problems ?? [];
  const palette = body.palette ?? [];
  const shown = (['light', 'dark'] as const).filter(
    (mode) => body.mode === 'auto' || body.mode === mode,
  );

  const paint = (mode: 'light' | 'dark', part: keyof ThemeColors, color: string) =>
    setBody({ ...body, [mode]: { ...body[mode], [part]: color === '' ? undefined : color } });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    save.mutate({ ulid: theme?.ulid, name: name.trim(), theme: body }, { onSuccess: onClose });
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90vh] max-w-2xl overflow-y-auto">
        <form className="flex flex-col gap-4" onSubmit={submit}>
          <DialogHeader>
            <DialogTitle>
              {theme ? t('themes.edit', { name: theme.name }) : t('themes.new')}
            </DialogTitle>
            <DialogDescription>{t('themes.dialogHint')}</DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-name`}>{t('themes.name')}</Label>
            <Input
              id={`${id}-name`}
              value={name}
              maxLength={60}
              onChange={(event) => setName(event.target.value)}
            />
          </div>
          <div className="grid gap-3 sm:grid-cols-3">
            <Pick
              label={t('themes.mode')}
              value={body.mode}
              options={MODES}
              name={(mode) => t(`themes.modes.${mode}`)}
              onChange={(mode) => setBody({ ...body, mode })}
            />
            <Pick
              label={t('themes.spacing')}
              value={body.spacing ?? 'normal'}
              options={SPACINGS}
              name={(spacing) => t(`themes.spacings.${spacing}`)}
              onChange={(spacing) => setBody({ ...body, spacing })}
            />
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={`${id}-radius`}>
                {t('themes.radius', { size: body.radius ?? 10 })}
              </Label>
              <input
                id={`${id}-radius`}
                type="range"
                min={0}
                max={24}
                className="h-10 accent-primary"
                value={body.radius ?? 10}
                onChange={(event) => setBody({ ...body, radius: Number(event.target.value) })}
              />
            </div>
          </div>

          <Tabs key={body.mode} defaultValue={shown[0]}>
            <TabsList>
              {shown.map((mode) => (
                <TabsTrigger key={mode} value={mode}>
                  {t(`themes.modes.${mode}`)}
                </TabsTrigger>
              ))}
            </TabsList>
            {shown.map((mode) => (
              <TabsContent key={mode} value={mode} className="flex flex-col gap-2">
                {PARTS.map((part) => (
                  <ColorField
                    key={part}
                    label={t(`themes.parts.${part}`)}
                    value={body[mode][part] ?? ''}
                    starter={
                      check.data ? sampleOf(check.data.look[mode], part) : STARTERS[mode][part]
                    }
                    onChange={(color) => paint(mode, part, color)}
                  />
                ))}
              </TabsContent>
            ))}
          </Tabs>

          <fieldset className="flex flex-col gap-2">
            <legend className="mb-1.5 text-sm font-medium">{t('themes.palette')}</legend>
            <div className="flex flex-wrap items-center gap-2">
              {palette.map((color, i) => (
                <span key={i} className="flex items-center rounded border border-input">
                  <input
                    type="color"
                    aria-label={t('themes.chartColor', { n: i + 1 })}
                    className="h-9 w-10 cursor-pointer bg-transparent p-1 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                    value={color}
                    onChange={(event) =>
                      setBody({ ...body, palette: palette.with(i, event.target.value) })
                    }
                  />
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    className="h-9 w-8"
                    aria-label={t('themes.removeColor', { n: i + 1 })}
                    onClick={() => setBody({ ...body, palette: palette.toSpliced(i, 1) })}
                  >
                    <Trash2 aria-hidden className="h-3.5 w-3.5" />
                  </Button>
                </span>
              ))}
              {palette.length < PALETTE_SIZE && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() =>
                    setBody({ ...body, palette: [...palette, CHART_STARTERS[palette.length]!] })
                  }
                >
                  <Plus aria-hidden className="h-4 w-4" /> {t('themes.addColor')}
                </Button>
              )}
            </div>
            <p className="text-xs text-muted-foreground">{t('themes.paletteHint')}</p>
          </fieldset>

          {check.data && (
            <div className="flex flex-wrap gap-3">
              {shown.map((mode) => (
                <ThemeSample
                  key={mode}
                  shades={check.data.look[mode]}
                  palette={body.palette}
                  radius={body.radius}
                />
              ))}
            </div>
          )}
          <div aria-live="polite" className="flex flex-col gap-1 text-sm text-destructive">
            {problems.map((problem) => (
              <p key={`${problem.mode}-${problem.what}-${problem.on}`}>{tellProblem(problem, t)}</p>
            ))}
            {save.error && <p>{problemOf(save.error, t)}</p>}
            {check.isError && <p>{problemOf(check.error, t)}</p>}
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('common:cancel')}
            </Button>
            <Button
              type="submit"
              disabled={name.trim() === '' || problems.length > 0 || save.isPending}
            >
              {t('common:save')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** The picker begins with the color that is there now. */
function sampleOf(
  shades: { accent: string; page: string; surface: string; ink: string },
  part: (typeof PARTS)[number],
): string {
  return { accent: shades.accent, page: shades.page, card: shades.surface, text: shades.ink }[part];
}

function Pick<T extends string>({
  label,
  value,
  options,
  name,
  onChange,
}: {
  label: string;
  value: T;
  options: readonly T[];
  name: (option: T) => string;
  onChange: (option: T) => void;
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <Label>{label}</Label>
      <Select value={value} onValueChange={(next) => onChange(next as T)}>
        <SelectTrigger aria-label={label}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {options.map((option) => (
            <SelectItem key={option} value={option}>
              {name(option)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}
