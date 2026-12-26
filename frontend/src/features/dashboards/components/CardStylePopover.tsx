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
import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { ColorField } from '@/features/widgets/components/prefs/ColorField';
import type { Block } from '@/shared/blocks/types';
import { appliesTo, type CardStyle } from '@/shared/blocks/card-style';
import { recastsOf } from '@/shared/blocks/recast';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';

interface Props {
  style: CardStyle | undefined;
  /** The block currently rendered in the cell — decides which knobs apply. */
  blockType: Block['type'] | undefined;
  /** Of the widget, which is over the card when it has no title of its own. */
  name?: string;
  onChange: (patch: Partial<CardStyle>) => void;
}

const FLAGS = ['showValues', 'stacked', 'horizontal', 'panels'] as const;
const SELECT =
  'h-8 w-full rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

export function CardStylePopover({ style, blockType, name, onChange }: Props) {
  const { t } = useTranslation('dash');
  const id = useId();
  const recasts = recastsOf(blockType);
  // The rest is offered for the chart that is drawn, and not for the one of the widget.
  const drawn = style?.type && recasts.includes(style.type) ? style.type : blockType;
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
      <PopoverContent align="end" className="flex max-h-[70vh] w-64 flex-col gap-3 overflow-y-auto">
        <p className="text-xs font-semibold">{t('cardStyle.title')}</p>

        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-title`}>{t('cardStyle.name')}</Label>
          <Input
            id={`${id}-title`}
            className="h-8 text-xs"
            value={style?.title ?? ''}
            placeholder={name}
            maxLength={120}
            onChange={(event) => onChange({ title: event.target.value || undefined })}
          />
        </div>

        {recasts.length > 0 && (
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-type`}>{t('cardStyle.type')}</Label>
            <select
              id={`${id}-type`}
              className={SELECT}
              value={style?.type ?? ''}
              onChange={(event) =>
                onChange({ type: (event.target.value || undefined) as CardStyle['type'] })
              }
            >
              <option value="">{t('cardStyle.asIs')}</option>
              {recasts.map((type) => (
                <option key={type} value={type}>
                  {t(`cardStyle.types.${type}`)}
                </option>
              ))}
            </select>
          </div>
        )}

        {appliesTo('legend', drawn) && (
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-legend`}>{t('cardStyle.legend')}</Label>
            <select
              id={`${id}-legend`}
              className={SELECT}
              value={style?.legend ?? ''}
              onChange={(event) =>
                onChange({ legend: (event.target.value || undefined) as CardStyle['legend'] })
              }
            >
              <option value="">{t('cardStyle.asIs')}</option>
              {(['auto', 'bottom', 'right', 'off'] as const).map((place) => (
                <option key={place} value={place}>
                  {t(`cardStyle.legends.${place}`)}
                </option>
              ))}
            </select>
          </div>
        )}

        {FLAGS.filter((flag) => appliesTo(flag, drawn)).map((flag) => (
          <div key={flag} className="flex items-center justify-between gap-2">
            <Label htmlFor={`${id}-${flag}`}>{t(`cardStyle.${flag}`)}</Label>
            <select
              id={`${id}-${flag}`}
              className={`${SELECT} !w-auto`}
              value={style?.[flag] === undefined ? '' : String(style[flag])}
              onChange={(event) =>
                onChange({
                  [flag]: event.target.value === '' ? undefined : event.target.value === 'true',
                })
              }
            >
              <option value="">{t('cardStyle.asIs')}</option>
              <option value="true">{t('cardStyle.yes')}</option>
              <option value="false">{t('cardStyle.no')}</option>
            </select>
          </div>
        ))}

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
