/**
 * The SQL that a question becomes, to read, to copy, or to go on from. The server gives it only to
 * whoever may write SQL on the connection.
 */
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Check, Copy } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { useDatasources } from '@/features/datasources/queries';
import { useCurrentRole } from '@/features/organizations/queries';
import type { AskedQuestion } from '@/features/transforms/types';
import { formatSql } from '@/features/widgets/lib/sql-format';
import { ApiError, errorKey } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import type { WrittenSql } from '../api';
import { stashHandoff } from '../lib/handoff';
import { saveSpec } from '../lib/question-spec';
import { MAX_SQL_PARAMS, sqlFromQuestion } from '../lib/sql-from-question';
import { useWrittenSql } from '../queries';
import type { ExploreQuestion } from '../types';

export function QuestionSqlDialog({
  question,
  dataSourceUlid,
  onClose,
}: {
  question: ExploreQuestion;
  dataSourceUlid: string | null;
  onClose: () => void;
}) {
  const { t } = useTranslation('explore');
  const { t: tErrors } = useTranslation('errors');
  const written = useWrittenSql(question);

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{t('sql.title')}</DialogTitle>
          <DialogDescription>{t('sql.description')}</DialogDescription>
        </DialogHeader>
        {written.isPending && <Skeleton className="h-48" />}
        {written.isError && (
          <p role="alert" className="text-sm text-destructive">
            {written.error instanceof ApiError
              ? tErrors(errorKey(written.error), { defaultValue: written.error.message })
              : tErrors('http.unexpected')}
          </p>
        )}
        {written.data && (
          <Shown written={written.data} question={question} dataSourceUlid={dataSourceUlid} />
        )}
      </DialogContent>
    </Dialog>
  );
}

function Shown({
  written,
  question,
  dataSourceUlid,
}: {
  written: WrittenSql;
  question: ExploreQuestion;
  dataSourceUlid: string | null;
}) {
  const { t } = useTranslation('explore');
  const navigate = useNavigate();
  const [copied, setCopied] = useState(false);
  const connections = useDatasources();
  const engine = connections.data?.find(({ ulid }) => ulid === dataSourceUlid)?.engine ?? null;
  // What the formatter does not read stays as it came.
  const laidOut = useQuery({
    queryKey: ['sql', 'format', engine, written.sql],
    queryFn: () => formatSql(written.sql, engine).catch(() => written.sql),
    staleTime: Infinity,
    gcTime: 60_000,
  });
  const sql = laidOut.data ?? written.sql;
  const tooMany = written.params.length > MAX_SQL_PARAMS;

  const copy = () =>
    void navigator.clipboard
      ?.writeText(sql)
      .then(() => setCopied(true))
      .catch(() => toast.error(t('sql.copyFailed')));

  const convert = () => {
    const spec = { ...sqlFromQuestion(written, question), sql };
    stashHandoff({ kind: 'sql', datasetUlid: null, dataSourceUlid, name: '', spec });
    void navigate(`/widgets/new?kind=sql&datasource=${dataSourceUlid}&from=explore`);
  };

  // A table of the lake is made again from the model, so it follows the model when it changes.
  const { can } = useCurrentRole();
  const { datasetUlid } = question.source;
  const mayKeep = engine === 'lake' && datasetUlid && written.whole && can('transforms');
  const keep = () => {
    const asked: AskedQuestion = { datasetUlid: datasetUlid ?? '', spec: saveSpec(question) };
    void navigate('/transforms/new', { state: asked });
  };

  return (
    <>
      <pre
        tabIndex={0}
        aria-label={t('sql.title')}
        className="max-h-[45dvh] overflow-auto whitespace-pre-wrap rounded-md border border-border bg-muted/50 p-3 font-mono text-xs"
      >
        {sql}
      </pre>
      {written.params.length > 0 && (
        <section aria-label={t('sql.values')} className="text-xs">
          <h3 className="mb-1 font-medium">{t('sql.values')}</h3>
          <dl className="grid max-h-32 grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-0.5 overflow-y-auto">
            {written.params.map((param) => (
              <div key={param.name} className="contents">
                <dt className="font-mono text-muted-foreground">:{param.name}</dt>
                <dd className="break-words">{param.default}</dd>
              </div>
            ))}
          </dl>
        </section>
      )}
      <ul className="list-disc pl-4 text-xs text-muted-foreground">
        <li>{t('sql.today')}</li>
        {!written.whole && <li>{t('sql.notWhole')}</li>}
        {tooMany && <li>{t('sql.tooMany', { max: MAX_SQL_PARAMS })}</li>}
      </ul>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={copy}>
          {copied ? (
            <Check aria-hidden className="h-4 w-4" />
          ) : (
            <Copy aria-hidden className="h-4 w-4" />
          )}
          <span aria-live="polite">{t(copied ? 'sql.copied' : 'sql.copy')}</span>
        </Button>
        {mayKeep && (
          <Button type="button" variant="outline" onClick={keep}>
            {t('sql.toTable')}
          </Button>
        )}
        <Button type="button" disabled={tooMany || dataSourceUlid === null} onClick={convert}>
          {t('sql.convert')}
        </Button>
      </DialogFooter>
    </>
  );
}
