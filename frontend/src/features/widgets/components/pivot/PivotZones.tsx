/** Row/column/value zones, stacked on phones. The shell owns the drag context;
 * each row also exposes explicit reorder and move actions. Visual preferences
 * live in the inspector, independently of the data configuration.
 */
import type { Dataset } from '@/features/datasets/types';
import { useBuilderStore, type PivotZoneId } from '../../builder-store';
import { pivotZoneAccepts, type WellAccept } from '../../lib/field-compat';
import type { PivotZonesState } from '../../lib/field-compat';
import type { CatalogItem } from '../../lib/model-fields';
import { calculationContext } from '../../lib/calculations';
import { CalculationsSection } from '../calculations/CalculationsSection';
import { PivotZone } from './PivotZone';

const ZONES: PivotZoneId[] = ['rows', 'cols', 'values'];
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
  const setCalculations = useBuilderStore((s) => s.setPivotCalculations);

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
      <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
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
      <CalculationsSection
        calculations={pivot.calculations}
        context={calculationContext(
          catalog,
          pivot.values.map((v) => v.metric),
          [...pivot.rows, ...pivot.cols],
          { rows: pivot.rows.map((r) => r.field), cols: pivot.cols.map((c) => c.field) },
        )}
        onChange={setCalculations}
      />
    </div>
  );
}
