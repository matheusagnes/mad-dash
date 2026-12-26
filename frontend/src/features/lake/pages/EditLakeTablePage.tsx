/** /lake/:ulid/edit: the same questions as when it was made, on one page. */
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams } from 'react-router';
import { useDatasourceSchema } from '@/features/datasources/queries';
import { useCurrentRole } from '@/features/organizations/queries';
import { useCurrentOrganization } from '@/features/settings/queries';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { ChargeField } from '../components/ChargeField';
import { CheckFields, WhenItFails } from '../components/CheckFields';
import { ColumnChoices } from '../components/ColumnChoices';
import { ErrorBox, useProblem } from '../components/ErrorBox';
import { ModeFields } from '../components/ModeFields';
import { RhythmFields } from '../components/RhythmFields';
import { copiedOf, draftFrom, wishOf } from '../lib/draft';
import { lakeApi } from '../api';
import { lakeKeys, useLake, useLakeTable, useOffer, usePace, useUpdateTable } from '../queries';
import type { LakeTable, Offer } from '../types';

export function EditLakeTablePage() {
  const { ulid = '' } = useParams<{ ulid: string }>();
  const { t } = useTranslation('common');
  const table = useLakeTable(ulid);
  const offer = useOffer(
    table.data?.dataSourceUlid ?? '',
    table.data?.sourceTable ?? '',
    table.isSuccess,
  );
  const failed = table.isError ? table : offer.isError ? offer : null;

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-6">
      <header className="flex items-center gap-3">
        <Button asChild variant="ghost" size="icon" aria-label={t('back')}>
          <Link to={`/lake/${ulid}`}>
            <ArrowLeft aria-hidden className="h-4 w-4" />
          </Link>
        </Button>
        <h1 className="min-w-0 break-words text-xl font-semibold text-foreground">
          {table.data?.label ?? ''}
        </h1>
      </header>
      {failed && <ErrorBox error={failed.error} retry={failed.refetch} />}
      {!failed && !offer.isSuccess && <Skeleton className="h-72" />}
      {table.isSuccess && offer.isSuccess && (
        <Form key={table.data.ulid} table={table.data} offer={offer.data} />
      )}
    </div>
  );
}

function Form({ table, offer }: { table: LakeTable; offer: Offer }) {
  const { t } = useTranslation('lake');
  const { t: tCommon } = useTranslation('common');
  const { isAdmin } = useCurrentRole();
  const navigate = useNavigate();
  const problem = useProblem();
  const lake = useLake();
  const organization = useCurrentOrganization();
  const schema = useDatasourceSchema(table.dataSourceUlid);
  const client = useQueryClient();
  const update = useUpdateTable(table.ulid);
  const [draft, setDraft] = useState(() => draftFrom(table, offer));
  const pace = usePace(offer.charge ? table.dataSourceUlid : '');
  const [maxBytes, setMaxBytes] = useState<number | null>(null);
  const [rhythm, setRhythm] = useState(table.schedule);
  const save = useMutation({
    mutationFn: async () => {
      if (pace.data && maxBytes !== null) {
        await lakeApi.savePace(table.dataSourceUlid, { ...pace.data, maxBytes });
        await client.invalidateQueries({ queryKey: lakeKeys.all });
      }
      return update.mutateAsync(wishOf(draft, rhythm));
    },
    onSuccess: () => {
      toast.success(t('edit.saved'));
      void navigate(`/lake/${table.ulid}`);
    },
  });
  const ready = draft.label.trim() !== '' && copiedOf(draft).length > 0;

  return (
    <form
      className="flex flex-col gap-6"
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate();
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="lake-label">{t('edit.label')}</Label>
        <Input
          id="lake-label"
          maxLength={120}
          required
          value={draft.label}
          onChange={(event) => setDraft({ ...draft, label: event.target.value })}
        />
      </div>
      <RhythmFields
        value={rhythm}
        shortest={lake.data?.shortestMinutes ?? 15}
        timezone={organization.data?.timezone ?? 'America/Sao_Paulo'}
        onChange={setRhythm}
      />
      <section className="flex flex-col gap-3">
        <h2 className="text-sm font-semibold">{t('edit.mode')}</h2>
        <ModeFields
          id="mode"
          draft={draft}
          table={schema.data?.schema.tables.find((one) => one.name === table.sourceTable)}
          onChange={setDraft}
        />
        {offer.charge && pace.isSuccess && (
          <ChargeField value={maxBytes ?? pace.data.maxBytes} onChange={setMaxBytes} />
        )}
      </section>
      <section className="flex flex-col gap-3">
        <h2 className="text-sm font-semibold">{t('edit.checks')}</h2>
        <CheckFields id="checks" draft={draft} onChange={setDraft} />
        <WhenItFails holds={draft.holds} onChange={(holds) => setDraft({ ...draft, holds })} />
      </section>
      <section className="flex flex-col gap-3">
        <h2 className="text-sm font-semibold">{t('edit.columns')}</h2>
        <ColumnChoices id="columns" draft={draft} isAdmin={isAdmin} onChange={setDraft} />
      </section>
      <p className="text-sm text-muted-foreground">{t('edit.whole')}</p>
      {save.isError && (
        <p role="alert" className="text-sm font-medium text-destructive">
          {problem(save.error)}
        </p>
      )}
      <div className="flex flex-wrap justify-end gap-2">
        <Button asChild variant="outline">
          <Link to={`/lake/${table.ulid}`}>{tCommon('cancel')}</Link>
        </Button>
        <Button type="submit" disabled={!ready || save.isPending}>
          {tCommon('save')}
        </Button>
      </div>
    </form>
  );
}
