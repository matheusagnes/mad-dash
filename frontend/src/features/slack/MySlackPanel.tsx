import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { useCopy } from '@/lib/clipboard';
import { Button } from '@/shared/ui/button';
import { useLeaveSlack, useMySlack, useSlackCode } from './api';

/** Settings › My account: who the person is in Slack, for the assistant to answer them there. */
export function MySlackPanel() {
  const { t } = useTranslation('slack');
  const { role, isAdmin } = useCurrentRole();
  const mine = useMySlack(isAdmin || role === 'editor');
  const code = useSlackCode();
  const leave = useLeaveSlack();
  const { copied, copy } = useCopy();
  if (!mine.data || mine.data.team === null) return null;
  const { team, linked } = mine.data;

  return (
    <section aria-labelledby="my-slack-title" className="flex flex-col gap-3">
      <header>
        <h3 id="my-slack-title" className="text-base font-semibold">
          {t('mine.title')}
        </h3>
        <p className="text-sm text-muted-foreground">
          {t(linked ? 'mine.linked' : 'mine.hint', { team })}
        </p>
      </header>
      {code.data && !linked && (
        <div className="flex flex-col gap-2 rounded-lg border p-4 text-sm sm:max-w-xl">
          <div className="flex items-center gap-3">
            <code className="text-lg font-semibold tracking-wider">{code.data.code}</code>
            <Button size="sm" variant="outline" onClick={() => void copy(code.data.code)}>
              {t(copied ? 'copied' : 'mine.copy')}
            </Button>
          </div>
          <p className="text-muted-foreground">
            {t('mine.send', { team, count: code.data.minutes })}
          </p>
        </div>
      )}
      {(code.isError || leave.isError) && (
        <p role="alert" className="text-sm text-destructive">
          {t('notSaved')}
        </p>
      )}
      {linked ? (
        <Button
          size="sm"
          variant="outline"
          className="self-start"
          disabled={leave.isPending}
          onClick={() => leave.mutate(undefined)}
        >
          {t('mine.leave')}
        </Button>
      ) : (
        <Button
          size="sm"
          className="self-start"
          disabled={code.isPending}
          onClick={() => code.mutate()}
        >
          {t(code.data ? 'mine.another' : 'mine.code')}
        </Button>
      )}
    </section>
  );
}
