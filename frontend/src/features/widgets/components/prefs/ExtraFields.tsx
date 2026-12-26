/** The columns that are only in the tooltip, each series in its own chart, and the template of a list. */
import { useTranslation } from 'react-i18next';
import { Label } from '@/shared/ui/label';
import { useBuilderStore } from '../../builder-store';
import type { ShownColumn } from '../../lib/shown-columns';
import type { BlockType } from '../../types';
import { Section, SwitchField } from './fields';

const TOOLTIPS: BlockType[] = ['bar', 'bars', 'line', 'area', 'combo', 'donut', 'pie', 'funnel'];
const PANELS: BlockType[] = ['bars', 'line', 'area', 'combo'];
/** As in engine/widget. */
const MOST_COLUMNS = 8;
const MAX_TEMPLATE = 2000;

export function ExtraFields({ columns }: { columns: ShownColumn[] }) {
  const { t } = useTranslation('builder');
  const patchStyle = useBuilderStore((s) => s.patchStyle);
  const endCoalesce = useBuilderStore((s) => s.endCoalesce);
  const type = useBuilderStore((s) => s.draft.display.type);
  const { tooltip = [], panels, template = '' } = useBuilderStore((s) => s.draft.display.style);
  const numbers = columns.filter((column) => column.isNumber);
  const toggle = (name: string) => {
    const next = tooltip.includes(name)
      ? tooltip.filter((one) => one !== name)
      : [...tooltip, name];
    patchStyle({ tooltip: next.length > 0 ? next : undefined });
  };

  return (
    <>
      {PANELS.includes(type) && (
        <SwitchField
          label={t('extras.panels')}
          hint={t('extras.panelsHint')}
          value={panels === true}
          onChange={(on) => patchStyle({ panels: on || undefined })}
        />
      )}
      {TOOLTIPS.includes(type) && numbers.length > 1 && (
        <Section title={t('extras.tooltip')} isUsed={tooltip.length > 0}>
          <p className="text-xs text-muted-foreground">{t('extras.tooltipHint')}</p>
          {numbers.map(({ name, label }) => (
            <label key={name} className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={tooltip.includes(name)}
                disabled={!tooltip.includes(name) && tooltip.length >= MOST_COLUMNS}
                onChange={() => toggle(name)}
              />
              {label}
            </label>
          ))}
        </Section>
      )}
      {type === 'list' && (
        <Section title={t('extras.template')} isUsed={template !== ''}>
          <Label htmlFor="wb-pref-template" className="sr-only">
            {t('extras.template')}
          </Label>
          <textarea
            id="wb-pref-template"
            className="min-h-24 w-full rounded-md border border-input bg-background p-2 font-mono text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            value={template}
            maxLength={MAX_TEMPLATE}
            placeholder={'**{{#}}.** {{' + (columns[0]?.name ?? '') + '}}'}
            aria-describedby="wb-pref-template-hint"
            onChange={(event) =>
              patchStyle({ template: event.target.value || undefined }, 'template')
            }
            onBlur={() => endCoalesce()}
          />
          <p id="wb-pref-template-hint" className="text-xs text-muted-foreground">
            {t('extras.templateHint')}
          </p>
          <p className="flex flex-wrap gap-1.5">
            {[{ name: '#', label: t('extras.place') }, ...columns].map(({ name, label }) => (
              <button
                key={name}
                type="button"
                className="rounded-full border border-dashed px-2 py-0.5 text-xs text-muted-foreground hover:border-primary hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                onClick={() => patchStyle({ template: `${template}{{${name}}}` })}
              >
                + {label}
              </button>
            ))}
          </p>
        </Section>
      )}
    </>
  );
}
