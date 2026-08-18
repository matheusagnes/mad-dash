/**
 * Color picker for display.style — swatches + a native escape hatch.
 *
 * It stores the TOKEN STRING (`var(--c-3)`), never the resolved hex. That is
 * what keeps a chart correct in dark mode: the block carries the custom
 * property, the stylesheet redefines it per theme, and ECharts resolves it at
 * render time (echarts/theme.ts::resolveColor). A literal hex is available for
 * brand colors, and is exactly as literal as it looks — it will not re-theme.
 *
 * The native <input type="color"> fires continuously while dragging, so every
 * write coalesces into one undo entry and flushes on blur, like every other
 * control in the panel.
 */
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';

/** Token swatches, in the order the default palettes use them. */
export const COLOR_TOKENS = [
  'var(--c-1)',
  'var(--c-2)',
  'var(--c-3)',
  'var(--c-4)',
  'var(--c-5)',
  'var(--c-6)',
  'var(--pos)',
  'var(--warn)',
  'var(--neg)',
] as const;

interface Props {
  value: string | undefined;
  onChange: (value: string | undefined) => void;
  onCommit?: () => void;
  label?: string;
}

export function ColorField({ value, onChange, onCommit, label }: Props) {
  const { t } = useTranslation('builder');
  // The native input needs a concrete hex; a token has none until it is
  // resolved against the DOM, so fall back to a neutral rather than lie.
  const hex = value && value.startsWith('#') ? value : '#3565e8';

  return (
    <div className="flex flex-wrap items-center gap-1" role="group" aria-label={label ?? t('prefs.color')}>
      <button
        type="button"
        className={cn(
          'h-5 rounded border px-1.5 text-[10px] text-muted-foreground',
          value === undefined ? 'border-primary text-foreground' : 'border-input',
        )}
        title={t('prefs.colorAuto')}
        onClick={() => {
          onChange(undefined);
          onCommit?.();
        }}
      >
        {t('prefs.colorAuto')}
      </button>

      {COLOR_TOKENS.map((token) => (
        <button
          key={token}
          type="button"
          aria-label={token}
          aria-pressed={value === token}
          title={token}
          className={cn(
            'h-5 w-5 rounded border',
            value === token ? 'border-foreground ring-1 ring-foreground' : 'border-input',
          )}
          style={{ background: token }}
          onClick={() => {
            onChange(token);
            onCommit?.();
          }}
        />
      ))}

      <input
        type="color"
        aria-label={t('prefs.colorCustom')}
        title={t('prefs.colorCustom')}
        className="h-5 w-6 cursor-pointer rounded border border-input bg-transparent p-0"
        value={hex}
        onChange={(e) => onChange(e.target.value)}
        onBlur={() => onCommit?.()}
      />
    </div>
  );
}
