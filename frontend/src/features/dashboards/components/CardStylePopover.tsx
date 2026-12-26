/**
 * Per-PLACEMENT card style — the dashboard's own presentation override on top
 * of whatever the widget's spec says (see shared/blocks/card-style for why the
 * two layers are split).
 *
 * Everything here is Tier B: the override never enters the render request, so
 * a color change repaints instantly and the only traffic is the layout
 * autosave the editor already does.
 *
 * Controls only appear for block types that understand them — the same gating
 * applyCardStyle enforces — so the panel never offers a knob that does nothing.
 */
import { Palette } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ColorField } from '@/features/widgets/components/prefs/ColorField';
import type { Block } from '@/shared/blocks/types';
import type { CardStyle } from '@/shared/blocks/card-style';
import { Label } from '@/shared/ui/label';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';

interface Props {
  style: CardStyle | undefined;
  /** The block currently rendered in the cell — decides which knobs apply. */
  blockType: Block['type'] | undefined;
  onChange: (patch: Partial<CardStyle>) => void;
}

export function CardStylePopover({ style, blockType, onChange }: Props) {
  const { t } = useTranslation('dash');
  const isTrend = blockType === 'trend';
  const isKpis = blockType === 'kpis';

  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="grid h-6 w-6 place-items-center rounded text-muted-foreground hover:bg-secondary hover:text-foreground [@media(hover:none)]:h-11 [@media(hover:none)]:w-11"
          title={t('cardStyle.title')}
          aria-label={t('cardStyle.title')}
        >
          <Palette className="h-3 w-3" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="end" className="flex w-64 flex-col gap-3">
        <p className="text-xs font-semibold">{t('cardStyle.title')}</p>

        <div className="flex items-center justify-between gap-2">
          <Label htmlFor="cs-hide-title">{t('cardStyle.hideTitle')}</Label>
          <Switch
            id="cs-hide-title"
            checked={style?.hideTitle === true}
            onCheckedChange={(checked) => onChange({ hideTitle: checked || undefined })}
          />
        </div>

        <div className="flex items-center justify-between gap-2">
          <Label htmlFor="cs-hide-empty">{t('cardStyle.hideEmpty')}</Label>
          <Switch
            id="cs-hide-empty"
            aria-describedby="cs-hide-empty-hint"
            checked={style?.hideEmpty === true}
            onCheckedChange={(checked) => onChange({ hideEmpty: checked || undefined })}
          />
        </div>
        <p id="cs-hide-empty-hint" className="-mt-2 text-[10px] text-muted-foreground">
          {t('cardStyle.hideEmptyHint')}
        </p>

        {(isTrend || isKpis) && (
          <div className="flex flex-col gap-1.5">
            <Label>{t('cardStyle.variant')}</Label>
            <Select
              value={style?.variant ?? '__default'}
              onValueChange={(v) => onChange({ variant: v === '__default' ? undefined : v })}
            >
              <SelectTrigger className="h-8">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="__default">{t('cardStyle.variantDefault')}</SelectItem>
                {isTrend && <SelectItem value="kpi">{t('cardStyle.variantKpi')}</SelectItem>}
                {isKpis && <SelectItem value="boxed">{t('cardStyle.variantBoxed')}</SelectItem>}
              </SelectContent>
            </Select>
          </div>
        )}

        {isTrend && (
          <>
            <div className="flex flex-col gap-1.5">
              <Label>{t('cardStyle.accent')}</Label>
              <ColorField
                label={t('cardStyle.accent')}
                value={style?.accent}
                onChange={(accent) => onChange({ accent })}
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <Label>{t('cardStyle.spark')}</Label>
              <Select
                value={style?.spark ?? '__default'}
                onValueChange={(v) =>
                  onChange({
                    spark: v === '__default' ? undefined : (v as 'line' | 'area' | 'none'),
                  })
                }
              >
                <SelectTrigger className="h-8">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="__default">{t('cardStyle.variantDefault')}</SelectItem>
                  <SelectItem value="line">{t('cardStyle.sparkLine')}</SelectItem>
                  <SelectItem value="area">{t('cardStyle.sparkArea')}</SelectItem>
                  <SelectItem value="none">{t('cardStyle.sparkNone')}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </>
        )}

        {isKpis && (
          <div className="flex flex-col gap-1.5">
            <Label>{t('cardStyle.columns')}</Label>
            <Select
              value={style?.columns ? String(style.columns) : '__default'}
              onValueChange={(v) =>
                onChange({ columns: v === '__default' ? undefined : Number(v) })
              }
            >
              <SelectTrigger className="h-8">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="__default">{t('cardStyle.variantDefault')}</SelectItem>
                {[1, 2, 3, 4, 5, 6].map((n) => (
                  <SelectItem key={n} value={String(n)}>
                    {n}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        )}

        <p className="text-[10px] text-muted-foreground">{t('cardStyle.hint')}</p>
      </PopoverContent>
    </Popover>
  );
}
