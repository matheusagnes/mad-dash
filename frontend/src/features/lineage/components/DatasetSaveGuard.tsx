import { useCallback, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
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
import type { LineageDatasetUsage, LineageRef } from '../types';

/** One reference that is about to disappear, and who was using it. */
export interface BrokenRef {
  kind: 'field' | 'metric';
  name: string;
  usedBy: LineageRef[];
}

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

/**
 * References the proposed definition drops (removed outright, or renamed —
 * which reads identically from here: the old name is gone) that something
 * downstream still consumes.
 *
 * Exported for its own test: this comparison is the whole safety property, and
 * it must never fire on a definition that only ADDS things.
 */
export function brokenRefs(definition: unknown, usage: LineageDatasetUsage | undefined): BrokenRef[] {
  if (!usage) return [];

  const document = (definition ?? {}) as { fields?: unknown; metrics?: unknown };
  const fields = namesOf(document.fields);
  const metrics = namesOf(document.metrics);

  const broken: BrokenRef[] = [];
  for (const [name, usedBy] of Object.entries(usage.fields ?? {})) {
    if (usedBy.length > 0 && !fields.has(name)) broken.push({ kind: 'field', name, usedBy });
  }
  for (const [name, usedBy] of Object.entries(usage.metrics ?? {})) {
    if (usedBy.length > 0 && !metrics.has(name)) broken.push({ kind: 'metric', name, usedBy });
  }

  return broken;
}

/**
 * Save-path guard for the model editor.
 *
 * `run(definition, save)` calls `save()` straight through unless the edit
 * removes or renames a field/metric that a widget still reads — in which case
 * it opens a dialog naming the widgets and offers to cancel. That is the whole
 * contract: it never blocks, it only makes sure nobody breaks a dashboard by
 * accident, and an editor who means it is one click away.
 *
 * It is a hook rather than a wrapper component so the editor keeps owning its
 * own save button, its own disabled state and its own mutation.
 */
export function useDatasetSaveGuard(ulid: string | undefined) {
  const { t } = useTranslation('lineage');
  const usage = useDatasetUsage(ulid, Boolean(ulid));
  const [pending, setPending] = useState<BrokenRef[] | null>(null);
  const proceedRef = useRef<(() => void) | null>(null);

  const run = useCallback(
    (definition: unknown, proceed: () => void) => {
      const broken = brokenRefs(definition, usage.data);
      if (broken.length === 0) {
        proceed();
        return;
      }
      proceedRef.current = proceed;
      setPending(broken);
    },
    [usage.data],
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

        <ul className="flex max-h-64 flex-col gap-2 overflow-y-auto text-sm">
          {(pending ?? []).map((broken) => (
            <li key={`${broken.kind}:${broken.name}`} className="rounded-md border border-border p-2">
              <p className="font-medium text-foreground">
                {t(broken.kind === 'field' ? 'saveGuard.field' : 'saveGuard.metric', {
                  name: broken.name,
                })}
              </p>
              <p className="text-xs text-muted-foreground">
                {broken.usedBy.map((widget, index) => (
                  <span key={widget.id}>
                    {index > 0 && ', '}
                    {widget.href ? (
                      <Link to={widget.href} className="hover:underline">
                        {widget.name}
                      </Link>
                    ) : (
                      widget.name
                    )}
                  </span>
                ))}
              </p>
            </li>
          ))}
        </ul>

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
