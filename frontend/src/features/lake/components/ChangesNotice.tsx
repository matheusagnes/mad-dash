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
  AlertDialogTrigger,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';
import { useSettle } from '../queries';
import type { Decision, LakeChange, LakeTable } from '../types';
import { useProblem } from './ErrorBox';

/** What a person may decide about a change. The server has the same rule, and the last word. */
function decisionsOf(change: LakeChange): Decision[] {
  if (change.kind === 'new') return change.personal === '' ? ['copy', 'leave_out'] : ['leave_out'];
  const may: Decision[] = change.needed ? [] : ['remove'];
  if (change.kind === 'type') return change.type === '' ? may : ['accept', ...may];
  if (!change.needed) may.unshift('keep');
  return change.like === '' ? may : ['join', ...may];
}

/** The decisions after which all of the rows come again. */
const AGAIN: Decision[] = ['copy', 'remove', 'join', 'accept'];

/** The columns that are not at the origin as they were, each with what can be done about it. */
export function ChangesNotice({ table }: { table: LakeTable }) {
  const { t } = useTranslation('lake');
  const problem = useProblem();
  const settle = useSettle();
  const running = table.state === 'running';
  if (table.changes.length === 0) return null;

  const decide = (change: LakeChange, decision: Decision) =>
    settle.mutate(
      { ulid: table.ulid, column: change.name, decision },
      {
        onSuccess: () =>
          toast.success(t(AGAIN.includes(decision) ? 'changes.again' : 'changes.done')),
        onError: (error) => toast.error(problem(error)),
      },
    );

  return (
    <section
      aria-labelledby="lake-changes"
      className="flex flex-col gap-3 rounded-lg border border-amber-500/50 bg-amber-500/5 p-4 text-sm"
    >
      <div>
        <h2 id="lake-changes" className="font-semibold">
          {t('changes.title', { count: table.changes.length })}
        </h2>
        <p className="text-muted-foreground">
          {t(running ? 'changes.running' : 'changes.subtitle')}
        </p>
      </div>
      <ul className="flex flex-col divide-y divide-border">
        {table.changes.map((change) => {
          const decisions = decisionsOf(change);
          const id = `lake-change-${change.kind}-${change.name}`;
          const off = running || settle.isPending;
          return (
            <li key={id} className="flex flex-col gap-2 py-3 last:pb-0">
              <p id={id} className="break-words">
                <Says change={change} />
              </p>
              <div className="flex flex-wrap gap-2">
                {decisions.map((decision, at) =>
                  decision === 'remove' ? (
                    <Remove
                      key={decision}
                      change={change}
                      describedBy={id}
                      disabled={off}
                      onConfirm={() => decide(change, decision)}
                    />
                  ) : (
                    <Button
                      key={decision}
                      size="sm"
                      variant={at === 0 ? 'default' : 'outline'}
                      className="h-auto min-h-8 whitespace-normal"
                      aria-describedby={id}
                      disabled={off}
                      onClick={() => decide(change, decision)}
                    >
                      {t(
                        // Without a date of change every row comes again, and none with a value in it.
                        decision === 'keep' && table.mode === 'whole'
                          ? 'changes.decisions.keepEmpty'
                          : `changes.decisions.${decision}`,
                      )}
                    </Button>
                  ),
                )}
                {(change.needed || change.personal !== '' || change.type === '') && (
                  <Button asChild size="sm" variant="outline">
                    <Link to={`/lake/${table.ulid}/edit`} aria-describedby={id}>
                      {t('changes.choose')}
                    </Link>
                  </Button>
                )}
              </div>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

function Says({ change }: { change: LakeChange }) {
  const { t } = useTranslation('lake');
  const word = (type: string) =>
    t(`changes.types.${type.replace(/\(.*/, '')}`, { defaultValue: type });
  const said = [];
  switch (change.kind) {
    case 'new':
      said.push(t('changes.new', { column: change.name, type: word(change.type) }));
      if (change.personal !== '')
        said.push(t('changes.personal', { personal: t(`personal.${change.personal}`) }));
      break;
    case 'gone':
      said.push(t(change.needed ? 'changes.goneNeeded' : 'changes.gone', { column: change.name }));
      if (change.like !== '') said.push(t('changes.like', { like: change.like }));
      break;
    case 'type':
      said.push(
        change.type === ''
          ? t('changes.typeOut', { column: change.name, native: change.native })
          : t('changes.type', {
              column: change.name,
              was: word(change.was),
              type: word(change.type),
              native: change.native,
            }),
      );
  }
  return said.join(' ');
}

/** What is gone from the origin cannot be copied again, so this one asks first. */
function Remove({
  change,
  describedBy,
  disabled,
  onConfirm,
}: {
  change: LakeChange;
  describedBy: string;
  disabled: boolean;
  onConfirm: () => void;
}) {
  const { t } = useTranslation('lake');
  const { t: tCommon } = useTranslation('common');
  return (
    <AlertDialog>
      <AlertDialogTrigger asChild>
        <Button size="sm" variant="outline" aria-describedby={describedBy} disabled={disabled}>
          {t('changes.decisions.remove')}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle className="break-words">
            {t('changes.removeTitle', { column: change.name })}
          </AlertDialogTitle>
          <AlertDialogDescription>
            {t('changes.removeSays')} {change.kind === 'gone' && t('changes.removeForGood')}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
          <AlertDialogAction
            className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            onClick={onConfirm}
          >
            {t('changes.decisions.remove')}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
