import { useCallback, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { useDatasetUsage } from '../queries';
import type { LineageDatasetUsage } from '../types';
import { BrokenRefs, type BrokenRef } from './BrokenRefs';

/** `[{name: …}, …]` → the set of names, tolerating any junk in between. */
function namesOf(list: unknown): Set<string> {
  const names = new Set<string>();
  if (!Array.isArray(list)) return names;
  for (const entry of list) {
    const name = (entry as { name?: unknown } | null)?.name;
    if (typeof name === 'string' && name !== '') names.add(name);
  }
  return names;
}

type Parts = { fields?: unknown; metrics?: unknown; segments?: unknown };
type Used = LineageDatasetUsage['fields'] | undefined;

/** The conditions of each segment, to compare. */
function conditionsOf({ segments }: Parts): Map<string, string> {
  const list = Array.isArray(segments) ? (segments as Array<{ name: string; filter: unknown }>) : [];
  return new Map(list.map(({ name, filter }) => [name, JSON.stringify(filter)]));
}

/**
 * References the proposed definition drops (removed outright, or renamed —
 * which reads identically from here: the old name is gone) that something
 * downstream still consumes.
 *
 * A segment that has other conditions is one too: whoever uses it gets other numbers.
 *
 * Exported for its own test: this comparison is the whole safety property, and
 * it must never fire on a definition that only ADDS things.
 */
export function brokenRefs(
  definition: unknown,
  usage: LineageDatasetUsage | undefined,
  saved?: unknown,
): BrokenRef[] {
  const document = (definition ?? {}) as Parts;
  const removed = (kind: BrokenRef['kind'], used: Used, kept: unknown): BrokenRef[] => {
    const names = namesOf(kept);
    return Object.entries(used ?? {})
      .filter(([name, usedBy]) => usedBy.length > 0 && !names.has(name))
      .map(([name, usedBy]) => ({ kind, name, change: 'removed', usedBy }));
  };
  const before = conditionsOf((saved ?? {}) as Parts);
  const after = conditionsOf(document);
  const changed = Object.entries(usage?.segments ?? {})
    .filter(
      ([name, usedBy]) =>
        usedBy.length > 0 && before.has(name) && after.has(name) && before.get(name) !== after.get(name),
    )
    .map(([name, usedBy]): BrokenRef => ({ kind: 'segment', name, change: 'changed', usedBy }));

  return [
    ...removed('field', usage?.fields, document.fields),
    ...removed('metric', usage?.metrics, document.metrics),
    ...removed('segment', usage?.segments, document.segments),
    ...changed,
  ];
}

/**
 * Save-path guard for the model editor.
 *
 * `run(definition, save)` calls `save()` straight through unless the edit
 * removes or renames a part that a widget still reads, or changes a segment — in which case
 * it opens a dialog naming the widgets and offers to cancel. That is the whole
 * contract: it never blocks, it only makes sure nobody breaks a dashboard by
 * accident, and an editor who means it is one click away.
 *
 * It is a hook rather than a wrapper component so the editor keeps owning its
 * own save button, its own disabled state and its own mutation.
 */
export function useDatasetSaveGuard(ulid: string | undefined, saved?: unknown) {
  const { t } = useTranslation('lineage');
  const usage = useDatasetUsage(ulid, Boolean(ulid));
  const [pending, setPending] = useState<BrokenRef[] | null>(null);
  const proceedRef = useRef<(() => void) | null>(null);

  const run = useCallback(
    (definition: unknown, proceed: () => void) => {
      const broken = brokenRefs(definition, usage.data, saved);
      if (broken.length === 0) {
        proceed();
        return;
      }
      proceedRef.current = proceed;
      setPending(broken);
    },
    [usage.data, saved],
  );

  const confirm = () => {
    const proceed = proceedRef.current;
    proceedRef.current = null;
    setPending(null);
    proceed?.();
  };

  const dialog = (
    <AlertDialog open={pending !== null} onOpenChange={(open) => !open && setPending(null)}>
      <AlertDialogContent data-testid="dataset-save-guard">
        <AlertDialogHeader>
          <AlertDialogTitle>{t('saveGuard.title')}</AlertDialogTitle>
          <AlertDialogDescription>
            {t('saveGuard.description', { count: pending?.length ?? 0 })}
          </AlertDialogDescription>
        </AlertDialogHeader>

        <BrokenRefs broken={pending ?? []} />

        <AlertDialogFooter>
          <AlertDialogCancel>{t('saveGuard.cancel')}</AlertDialogCancel>
          <AlertDialogAction onClick={confirm}>{t('saveGuard.confirm')}</AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );

  // `ready` is informational: the guard degrades to "save immediately" while
  // the usage map is still in flight, and a host that would rather wait can.
  return { run, dialog, ready: !ulid || usage.isSuccess };
}
