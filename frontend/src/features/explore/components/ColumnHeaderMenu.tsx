/** What a click on the header of a column adds to the question: a part of it, or it with another. */
import { ChevronDown } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import {
  columnSteps,
  joinedFormula,
  nameAfter,
  partFormula,
  partsOf,
  typeOfPart,
  type ReadColumn,
} from '../lib/header-steps';
import type { ExploreQuestion, ExploreStepInput } from '../types';

export function ColumnHeaderMenu({
  column,
  values,
  others,
  question,
  catalog,
  onAdd,
}: {
  column: ReadColumn;
  /** The ones on the screen, which tell what a text is. */
  values: unknown[];
  others: ReadColumn[];
  question: ExploreQuestion;
  catalog: CatalogItem[];
  onAdd: (steps: ExploreStepInput[]) => void;
}) {
  const { t } = useTranslation('explore');
  const parts = partsOf(column, values).flatMap((part) => {
    const said = t(`header.${part}`);
    const steps = columnSteps(
      question,
      [column],
      {
        label: t('header.label', { part: said, column: column.label }),
        type: typeOfPart(part),
        write: ([name]) => partFormula(part, name),
      },
      catalog,
    );
    return steps ? [{ key: part, said, steps }] : [];
  });
  const joins = others.flatMap((other) => {
    const steps = columnSteps(
      question,
      [column, other],
      {
        label: t('header.joined', { a: column.label, b: other.label }),
        type: 'string',
        write: (names) => joinedFormula([column, other], names),
      },
      catalog,
    );
    return steps ? [{ key: nameAfter(other), said: other.label, steps }] : [];
  });
  if (parts.length + joins.length === 0) return null;

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={t('header.options', { column: column.label })}
        className="ml-1 inline-grid h-6 w-6 place-items-center rounded align-middle hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <ChevronDown aria-hidden className="h-3.5 w-3.5" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-h-80 overflow-y-auto">
        {parts.length > 0 && <DropdownMenuLabel>{t('header.extract')}</DropdownMenuLabel>}
        {parts.map(({ key, said, steps }) => (
          <DropdownMenuItem key={key} onSelect={() => onAdd(steps)}>
            {said}
          </DropdownMenuItem>
        ))}
        {joins.length > 0 && <DropdownMenuLabel>{t('header.joinWith')}</DropdownMenuLabel>}
        {joins.map(({ key, said, steps }) => (
          <DropdownMenuItem key={key} onSelect={() => onAdd(steps)}>
            {said}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
