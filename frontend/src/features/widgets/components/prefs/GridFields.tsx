/** How the rows and the columns of a table are laid out. */
import { useTranslation } from 'react-i18next';
import type { TableGrid } from '@/shared/blocks/types';
import { NARROWEST, WIDEST } from '@/shared/table/view';
import { useBuilderStore } from '../../builder-store';
import type { ShownColumn } from '../../lib/shown-columns';
import { ChoiceField, NumberField, Section, SwitchField } from './fields';

const FROZEN = ['0', '1', '2', '3', '4', '5'];

export function GridFields({ columns }: { columns: ShownColumn[] }) {
  const { t } = useTranslation('builder');
  const patchStyle = useBuilderStore((s) => s.patchStyle);
  const endCoalesce = useBuilderStore((s) => s.endCoalesce);
  const grid = useBuilderStore((s) => s.draft.display.style.grid) ?? {};

  const patch = (change: TableGrid, coalesce?: string) => {
    const next = JSON.parse(JSON.stringify({ ...grid, ...change })) as TableGrid;
    patchStyle({ grid: Object.keys(next).length > 0 ? next : undefined }, coalesce);
  };
  const widen = (name: string, width: number | undefined) => {
    const widths = { ...grid.widths };
    if (width === undefined) delete widths[name];
    else widths[name] = width;
    patch({ widths: Object.keys(widths).length > 0 ? widths : undefined }, `widths.${name}`);
  };

  return (
    <Section title={t('grid.title')} isUsed={Object.keys(grid).length > 0}>
      <ChoiceField<string>
        label={t('grid.freeze')}
        hint={t('grid.freezeHint')}
        value={String(grid.freeze ?? 1)}
        onChange={(value) => patch({ freeze: value === '1' ? undefined : Number(value) })}
        options={FROZEN.map((value) => ({
          value,
          label: t(value === '0' ? 'grid.none' : 'grid.columns', { count: Number(value) }),
        }))}
      />
      {(['list', 'stripes', 'numbers', 'wrap'] as const).map((name) => (
        <SwitchField
          key={name}
          label={t(`grid.${name}`)}
          value={grid[name] === true}
          onChange={(on) => patch({ [name]: on || undefined })}
        />
      ))}
      <fieldset className="flex flex-col gap-2">
        <legend className="text-sm font-medium">{t('grid.widths')}</legend>
        <p className="text-xs text-muted-foreground">
          {t('grid.widthsHint', { least: NARROWEST, most: WIDEST })}
        </p>
        <div className="grid grid-cols-2 gap-2">
          {columns.map((column) => (
            <NumberField
              key={column.name}
              label={column.label}
              min={NARROWEST}
              max={WIDEST}
              step={1}
              placeholder={t('grid.automatic')}
              value={grid.widths?.[column.name]}
              onChange={(width) => widen(column.name, width)}
              onBlur={() => {
                const width = grid.widths?.[column.name];
                const fits = width && Math.round(Math.min(WIDEST, Math.max(NARROWEST, width)));
                if (fits !== width) widen(column.name, fits || undefined);
                endCoalesce();
              }}
            />
          ))}
        </div>
      </fieldset>
    </Section>
  );
}
