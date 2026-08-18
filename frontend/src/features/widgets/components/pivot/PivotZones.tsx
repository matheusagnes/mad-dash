/**
 * PivotZones — the three horizontal drop zones ABOVE the preview (Linhas /
 * Colunas / Valores) plus the subtotal-toggle toolbar (Subtotais de linha ·
 * Totais de linha · Totais de coluna · Total geral → spec.pivot.options).
 * The zones live inside the shell's single DndContext together with the
 * DataRail catalog; the shell computes each zone's accept verdict for the
 * item being dragged (a catalog chip OR a chip moving between zones) so a
 * zone that cannot take it dims with the reason.
 */
import { useTranslation } from 'react-i18next';
import type { Dataset } from '@/features/datasets/types';
import { Switch } from '@/shared/ui/switch';
import { useBuilderStore, type PivotZoneId } from '../../builder-store';
import { pivotZoneAccepts, type WellAccept } from '../../lib/field-compat';
import type { PivotZonesState } from '../../lib/field-compat';
import type { CatalogItem } from '../../lib/model-fields';
import type { PivotOptions } from '../../types';
import { PivotZone } from './PivotZone';

const ZONES: PivotZoneId[] = ['rows', 'cols', 'values'];
const OPTIONS: Array<keyof PivotOptions> = [
  'rowSubtotals',
  'rowTotals',
  'colTotals',
  'grandTotal',
];

function OptionsToolbar() {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const options = useBuilderStore((s) => s.draft.pivot.options);

  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
      {OPTIONS.map((option) => (
        <label key={option} className="flex items-center gap-1.5 text-xs text-muted-foreground">
          <Switch
            checked={options[option]}
            onCheckedChange={(value) => store.setPivotOption(option, value)}
            aria-label={t(`pivot.options.${option}`)}
          />
          {t(`pivot.options.${option}`)}
        </label>
      ))}
    </div>
  );
}

export function PivotZones({
  dataset,
  catalog,
  activeItem,
  activeEntryId,
  onAdd,
}: {
  dataset: Dataset | null;
  catalog: CatalogItem[];
  /** The catalog item behind the current drag (rail chip OR zone chip). */
  activeItem: CatalogItem | null;
  /** Set when the drag is a zone chip — its id is excluded from the
   *  duplicate check so the source zone doesn't dim against itself. */
  activeEntryId: string | null;
  onAdd: (item: CatalogItem, zone: PivotZoneId) => void;
}) {
  const pivot = useBuilderStore((s) => s.draft.pivot);

  // Accept verdicts against the state MINUS the entry being moved (if any).
  const state: PivotZonesState =
    activeEntryId === null
      ? pivot
      : {
          rows: pivot.rows.filter((e) => e.id !== activeEntryId),
          cols: pivot.cols.filter((e) => e.id !== activeEntryId),
          values: pivot.values.filter((v) => v.id !== activeEntryId),
        };
  const acceptFor = (zone: PivotZoneId): WellAccept | null =>
    activeItem === null ? null : pivotZoneAccepts(zone, activeItem, state);

  return (
    <div className="flex flex-col gap-2">
      <div className="grid grid-cols-3 gap-2">
        {ZONES.map((zone) => (
          <PivotZone
            key={zone}
            zone={zone}
            dataset={dataset}
            catalog={catalog}
            accept={acceptFor(zone)}
            onAdd={onAdd}
          />
        ))}
      </div>
      <OptionsToolbar />
    </div>
  );
}
