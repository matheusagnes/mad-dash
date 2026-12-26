import { useTranslation } from 'react-i18next';
import { isColor, type Shades } from '@/shared/look';

const SIDES = [38, 64, 50, 82];

/** A small dashboard with the colors of a theme. */
export function ThemeSample({
  shades,
  palette,
  radius = 10,
  small = false,
}: {
  shades: Shades;
  palette?: string[] | null;
  radius?: number | null;
  small?: boolean;
}) {
  const { t } = useTranslation('brand');
  const bars = [...(palette ?? []).filter(isColor), shades.accent];
  if (small) {
    return (
      <span
        className="flex h-9 w-14 items-end justify-center gap-0.5 rounded border p-1.5"
        style={{ background: shades.surface, borderColor: shades.line }}
      >
        {SIDES.map((height, i) => (
          <span
            key={i}
            className="w-1.5"
            style={{ height: `${height}%`, background: shades.accent }}
          />
        ))}
      </span>
    );
  }
  return (
    <div className="flex-1 basis-48 p-3" style={{ background: shades.page, borderRadius: 8 }}>
      <div
        className="border p-3"
        style={{
          background: shades.surface,
          borderColor: shades.line,
          borderRadius: radius ?? 10,
          color: shades.ink,
        }}
      >
        <p className="text-sm font-bold">{t('sample.title')}</p>
        <p className="text-xs" style={{ color: shades.muted }}>
          {t('sample.text')}
        </p>
        <div className="mt-2 flex h-14 items-end gap-1.5" aria-hidden="true">
          {SIDES.map((height, i) => (
            <span
              key={i}
              className="flex-1"
              style={{ height: `${height}%`, background: bars[i % bars.length] }}
            />
          ))}
        </div>
        <span
          className="mt-3 inline-block px-3 py-1 text-xs font-semibold"
          style={{ background: shades.accent, color: shades.onAccent, borderRadius: 6 }}
        >
          {t('sample.button')}
        </span>
      </div>
    </div>
  );
}
