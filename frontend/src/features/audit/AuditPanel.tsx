import { Download } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { LoadFailed } from '@/features/account/LoadFailed';
import { when } from '@/features/account/when';
import { useOrganizationMembers } from '@/features/organizations/queries';
import { downloadBlob } from '@/lib/download';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { auditFile, useAudit, type AuditEvent, type AuditFilters } from './api';

const NONE: AuditFilters = {};
const selectClass =
  'h-10 w-full rounded-md border border-input bg-background px-3 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

/** What people did in the organization. It is only read here: nothing changes it. */
export function AuditPanel() {
  const { t, i18n } = useTranslation('audit');
  const members = useOrganizationMembers();
  const [filters, setFilters] = useState(NONE);
  const [page, setPage] = useState(1);
  const [saving, setSaving] = useState(false);
  const audit = useAudit(filters, page);
  const filtered = Object.values(filters).some(Boolean);
  const choose = (chosen: AuditFilters) => {
    setFilters({ ...filters, ...chosen });
    setPage(1);
  };
  const save = async (format: 'csv' | 'json') => {
    setSaving(true);
    try {
      const day = new Date().toISOString().slice(0, 10);
      downloadBlob(await auditFile(filters, format), `audit-${day}.${format}`);
    } catch {
      toast.error(t('fileFailed'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0 flex-1 basis-72">
          <h3 className="text-base font-semibold">{t('title')}</h3>
          <p className="text-sm text-muted-foreground">{t('hint')}</p>
          {!!audit.data?.retentionDays && (
            <p className="text-sm text-muted-foreground">
              {t('kept', { count: audit.data.retentionDays })}
            </p>
          )}
        </div>
        <div className="flex gap-2">
          {(['csv', 'json'] as const).map((format) => (
            <Button
              key={format}
              size="sm"
              variant="outline"
              className="min-h-11"
              disabled={saving}
              onClick={() => void save(format)}
            >
              <Download aria-hidden className="h-4 w-4" />
              {t(`save.${format}`)}
            </Button>
          ))}
        </div>
      </header>

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Field label={t('person')}>
          <select
            className={selectClass}
            value={filters.person ?? ''}
            onChange={(event) => choose({ person: event.target.value })}
          >
            <option value="">{t('anyone')}</option>
            {members.data?.map((member) => (
              <option key={member.ulid} value={member.ulid}>
                {member.name}
              </option>
            ))}
          </select>
        </Field>
        <Field label={t('action')}>
          <select
            className={selectClass}
            value={filters.action ?? ''}
            onChange={(event) => choose({ action: event.target.value })}
          >
            <option value="">{t('anything')}</option>
            {audit.data?.actions.map((action) => (
              <option key={action} value={action}>
                {t(`actions.${action}`, { defaultValue: action })}
              </option>
            ))}
          </select>
        </Field>
        <Field label={t('from')}>
          <Input
            type="date"
            className="dark:[color-scheme:dark]"
            max={filters.to}
            value={filters.from ?? ''}
            onChange={(event) => choose({ from: event.target.value })}
          />
        </Field>
        <Field label={t('to')}>
          <Input
            type="date"
            className="dark:[color-scheme:dark]"
            min={filters.from}
            value={filters.to ?? ''}
            onChange={(event) => choose({ to: event.target.value })}
          />
        </Field>
      </div>

      {audit.isPending && <Skeleton className="h-40 w-full" />}
      {audit.isError && <LoadFailed retry={() => void audit.refetch()} />}
      {audit.isSuccess && audit.data.items.length === 0 && (
        <div className="flex flex-col items-center gap-3 rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
          {t(filtered ? 'nothingFound' : 'empty')}
          {filtered && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                setFilters(NONE);
                setPage(1);
              }}
            >
              {t('clear')}
            </Button>
          )}
        </div>
      )}
      {audit.isSuccess && audit.data.items.length > 0 && (
        <ul
          aria-label={t('title')}
          aria-busy={audit.isPlaceholderData}
          className="flex flex-col divide-y divide-border rounded-lg border border-border"
        >
          {audit.data.items.map((event) => (
            <Line key={event.id} event={event} locale={i18n.language} />
          ))}
        </ul>
      )}
      {audit.isSuccess && audit.data.pages > 1 && (
        <div className="flex items-center gap-3 text-sm">
          <Button
            size="sm"
            variant="outline"
            disabled={page === 1}
            onClick={() => setPage(page - 1)}
          >
            {t('account:signIns.previous')}
          </Button>
          <span className="text-muted-foreground">
            {t('account:signIns.page', { page, pages: audit.data.pages })}
          </span>
          <Button
            size="sm"
            variant="outline"
            disabled={page >= audit.data.pages}
            onClick={() => setPage(page + 1)}
          >
            {t('account:signIns.next')}
          </Button>
        </div>
      )}
    </section>
  );
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="flex min-w-0 flex-col gap-1 text-sm">
      {label}
      {children}
    </label>
  );
}

function Line({ event, locale }: { event: AuditEvent; locale: string }) {
  const { t } = useTranslation('audit');
  const who =
    event.actor ??
    t(
      event.channel === 'public' || event.channel === 'embed'
        ? 'visitor'
        : `channels.${event.channel}`,
    );
  const { subject } = event;
  const about = subject && [t(`subjects.${subject.kind}`, { defaultValue: '' }), subject.name];

  return (
    <li className="flex flex-col gap-1 px-4 py-3 text-sm">
      <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
        <span className="min-w-0 break-words font-medium" title={event.person?.email}>
          {who}
        </span>
        <span className="min-w-0 break-words">
          {t(`actions.${event.action}`, { defaultValue: event.action })}
          {about && `: ${about.filter(Boolean).join(' ')}`}
        </span>
        <time dateTime={event.at} className="ml-auto text-xs text-muted-foreground">
          {when(event.at, locale)}
        </time>
      </div>
      <p className="break-words text-xs text-muted-foreground">
        {[t(`channels.${event.channel}`), event.ipAddress, ...details(event.details, t)]
          .filter(Boolean)
          .join(' · ')}
      </p>
    </li>
  );
}

type Say = (key: string, options?: Record<string, unknown>) => string;

/** "Role: editor", for the details that have a name here. The file has all of them. */
function details(of: Record<string, unknown>, t: Say): string[] {
  return Object.entries(of).flatMap(([key, value]) => {
    const name = t(`details.${key}`, { defaultValue: '' });
    if (name === '') return [];
    if (typeof value === 'boolean') return [`${name}: ${t(value ? 'yes' : 'no')}`];
    if (Array.isArray(value)) {
      const words = key === 'changed' ? value.map((part) => t(`parts.${part}`)) : value;
      return words.length > 0 ? [`${name}: ${words.join(', ')}`] : [];
    }
    if (typeof value === 'string' || typeof value === 'number')
      return [`${name}: ${t(`values.${value}`, { defaultValue: String(value) })}`];
    return [];
  });
}
