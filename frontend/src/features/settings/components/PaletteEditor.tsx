/** The colors that the charts of the organization take turns with, everywhere they show. */
import { Plus, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { contrast } from '@/shared/blocks/color';
import { PALETTE_SIZE } from '@/shared/blocks/palette';
import { Button } from '@/shared/ui/button';

/** Behind the charts in the light and in the dark mode (tokens.css). */
const SURFACES = { light: '#ffffff', dark: '#151b28' } as const;
/** Less than this and a bar or a line is hard to tell from what is behind it (WCAG 1.4.11). */
const LEAST_CONTRAST = 3;
/** What a new color begins with, in turns. */
const STARTERS = ['#2563eb', '#c2410c', '#0f766e', '#9333ea', '#be123c', '#4d7c0f'];

export function PaletteEditor({
  palette,
  isBusy,
  onSave,
}: {
  palette: string[];
  isBusy: boolean;
  onSave: (palette: string[] | null) => void;
}) {
  const { t } = useTranslation('settings');
  const [colors, setColors] = useState(palette);
  const isChanged = colors.join() !== palette.join();
  const set = (i: number, color: string) => setColors(colors.with(i, color));

  return (
    <div className="flex flex-col gap-3">
      <ol className="flex flex-col gap-2">
        {colors.map((color, i) => {
          const faint = (['light', 'dark'] as const).filter(
            (mode) => contrast(color, SURFACES[mode]) < LEAST_CONTRAST,
          );
          const name = t('organization.palette.color', { n: i + 1 });
          return (
            <li key={i} className="flex flex-wrap items-center gap-2">
              <input
                type="color"
                aria-label={name}
                aria-describedby={faint.length ? `palette-faint-${i}` : undefined}
                className="h-9 w-12 cursor-pointer rounded border border-input bg-transparent p-1 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                value={color}
                disabled={isBusy}
                onChange={(event) => set(i, event.target.value)}
              />
              <span className="font-mono text-sm">{color}</span>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                aria-label={t('organization.palette.remove', { name })}
                disabled={isBusy}
                onClick={() => setColors(colors.toSpliced(i, 1))}
              >
                <Trash2 aria-hidden className="h-4 w-4" />
              </Button>
              {faint.length > 0 && (
                <span id={`palette-faint-${i}`} className="text-xs text-foreground">
                  {t(`organization.palette.faint.${faint.length === 2 ? 'both' : faint[0]}`)}
                </span>
              )}
            </li>
          );
        })}
      </ol>
      <div className="flex flex-wrap gap-2">
        {colors.length < PALETTE_SIZE && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={isBusy}
            onClick={() => setColors([...colors, STARTERS[colors.length]!])}
          >
            <Plus aria-hidden className="h-4 w-4" />
            {t('organization.palette.add')}
          </Button>
        )}
        <Button
          type="button"
          size="sm"
          disabled={isBusy || !isChanged}
          onClick={() => onSave(colors.length ? colors : null)}
        >
          {t('organization.palette.save')}
        </Button>
      </div>
    </div>
  );
}
