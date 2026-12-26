/**
 * Settings › Organization — the organization-wide time zone, the language
 * the workspace PUBLISHES in and the colors of its charts.
 *
 * What the zone actually does: it is the calendar the server groups by, so
 * day/week/month buckets in charts are cut at midnight IN THAT ZONE instead
 * of at UTC midnight. That only lines up if the connected databases store
 * datetimes in UTC, which is the assumption spelled out in the copy — and
 * SQLite has no zone conversion at all, so those sources ignore it.
 *
 * Non-admins see the current value read-only. The gate is cosmetic: the API
 * enforces it and answers 403, which is why a failed PATCH still renders the
 * server's error rather than being swallowed.
 */
import { useTranslation } from 'react-i18next';
import { SUPPORTED_LOCALES } from '@/app/i18n';
import { useCurrentRole } from '@/features/organizations/queries';
import { ApiError } from '@/lib/http';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import type { Formats } from '@/shared/formats';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useCurrentOrganization, useUpdateOrganization } from '../queries';
import { FormatsEditor } from './FormatsEditor';
import { HomePageSelect } from './HomePageSelect';
import { PaletteEditor } from './PaletteEditor';
import { TimezoneSelect } from './TimezoneSelect';

/** Sentinel for "no workspace language" — Radix Select forbids an empty value. */
const UNSET = '__unset';

export function OrganizationPanel() {
  const { t } = useTranslation('settings');
  const { t: tErrors } = useTranslation('errors');
  const { can } = useCurrentRole();
  const allowed = can('settings');
  const organization = useCurrentOrganization();
  const update = useUpdateOrganization();

  const timezone = organization.data?.timezone ?? null;
  const locale = organization.data?.locale ?? null;

  const failed = (failure: unknown) =>
    toast.error(
      tErrors(failure instanceof ApiError ? failure.code : 'http.unexpected', {
        defaultValue: tErrors('http.unexpected'),
      }),
    );

  const save = (zone: string | null) => {
    if (zone === timezone) return;
    update.mutate(
      { timezone: zone },
      {
        onSuccess: () =>
          toast.success(
            zone === null
              ? t('organization.timezone.cleared')
              : t('organization.timezone.saved', { zone }),
          ),
        onError: failed,
      },
    );
  };

  const saveLocale = (next: string | null) => {
    if (next === locale) return;
    update.mutate(
      { locale: next },
      {
        onSuccess: () =>
          toast.success(
            next === null
              ? t('organization.locale.cleared')
              : t('organization.locale.saved', {
                  language: t(`organization.locale.names.${next}`),
                }),
          ),
        onError: failed,
      },
    );
  };

  const palette = organization.data?.palette ?? [];
  const savePalette = (next: string[] | null) =>
    update.mutate(
      { palette: next },
      {
        onSuccess: () =>
          toast.success(t(`organization.palette.${next === null ? 'cleared' : 'saved'}`)),
        onError: failed,
      },
    );

  const saveFormats = (formats: Formats) =>
    update.mutate(
      { formats },
      { onSuccess: () => toast.success(t('organization.formats.saved')), onError: failed },
    );

  const errorMessage = update.error
    ? update.error instanceof ApiError
      ? tErrors(update.error.code, { defaultValue: tErrors('http.unexpected') })
      : tErrors('http.unexpected')
    : null;

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h2 className="text-base font-semibold text-foreground">{t('organization.title')}</h2>
        <p className="text-sm text-muted-foreground">{t('organization.subtitle')}</p>
      </header>

      <div className="flex flex-col gap-2 rounded-lg border border-border p-4">
        <div>
          <h3 className="text-sm font-medium text-foreground">
            {t('organization.timezone.label')}
          </h3>
          <p className="text-xs text-muted-foreground">{t('organization.timezone.help')}</p>
        </div>

        {organization.isPending ? (
          <Skeleton className="h-10 w-full" />
        ) : (
          // role=status so the change is announced after a save, and so the
          // current value stays addressable while the picker lists it too.
          <p role="status" className="text-sm text-foreground">
            {timezone === null ? (
              <span className="text-muted-foreground">{t('organization.timezone.unset')}</span>
            ) : (
              <span className="font-mono">{timezone}</span>
            )}
          </p>
        )}

        {allowed ? (
          <TimezoneSelect
            value={timezone}
            disabled={organization.isPending || update.isPending}
            onChange={save}
          />
        ) : (
          <p className="text-xs text-muted-foreground">{t('organization.timezone.adminOnly')}</p>
        )}

        {errorMessage && (
          <p role="alert" className="text-xs text-destructive">
            {errorMessage}
          </p>
        )}

        <ul className="flex list-disc flex-col gap-1 pl-4 text-xs text-muted-foreground">
          <li>{t('organization.timezone.assumesUtc')}</li>
          <li>{t('organization.timezone.unsetMeaning')}</li>
          <li>{t('organization.timezone.sqliteNote')}</li>
        </ul>
      </div>

      {/* Publishing language. Deliberately NOT the studio language (each
          member picks their own in the top bar): this is what a public link
          and an embedded iframe speak, because a published dashboard is an
          artifact with an author rather than a conversation with a reader. */}
      <div className="flex flex-col gap-2 rounded-lg border border-border p-4">
        <div>
          <h3 className="text-sm font-medium text-foreground">{t('organization.locale.label')}</h3>
          <p className="text-xs text-muted-foreground">{t('organization.locale.help')}</p>
        </div>

        {organization.isPending ? (
          <Skeleton className="h-10 w-full" />
        ) : (
          // aria-live rather than role="status": the zone readout above is
          // already the section's one named status region, and two of them
          // would make neither addressable.
          <p aria-live="polite" className="text-sm text-foreground">
            {locale === null ? (
              <span className="text-muted-foreground">{t('organization.locale.unset')}</span>
            ) : (
              t(`organization.locale.names.${locale}`)
            )}
          </p>
        )}

        {allowed ? (
          <Select
            value={locale ?? UNSET}
            disabled={organization.isPending || update.isPending}
            onValueChange={(value) => saveLocale(value === UNSET ? null : value)}
          >
            <SelectTrigger className="w-full sm:w-72" aria-label={t('organization.locale.label')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={UNSET}>{t('organization.locale.clear')}</SelectItem>
              {SUPPORTED_LOCALES.map((value) => (
                <SelectItem key={value} value={value}>
                  {t(`organization.locale.names.${value}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : (
          <p className="text-xs text-muted-foreground">{t('organization.locale.adminOnly')}</p>
        )}

        <ul className="flex list-disc flex-col gap-1 pl-4 text-xs text-muted-foreground">
          <li>{t('organization.locale.notStudio')}</li>
          <li>{t('organization.locale.unsetMeaning')}</li>
          <li>{t('organization.locale.override')}</li>
        </ul>
      </div>

      {organization.data && (
        <FormatsEditor
          formats={organization.data.formats ?? {}}
          disabled={!allowed || update.isPending}
          isReadOnly={!allowed}
          onChange={saveFormats}
        />
      )}
      {allowed && <HomePageSelect />}

      <div className="flex flex-col gap-3 rounded-lg border border-border p-4">
        <div>
          <h3 className="text-sm font-medium text-foreground">{t('organization.palette.label')}</h3>
          <p className="text-xs text-muted-foreground">{t('organization.palette.help')}</p>
        </div>
        {organization.isPending ? (
          <Skeleton className="h-10 w-full" />
        ) : allowed ? (
          <PaletteEditor
            key={palette.join()}
            palette={palette}
            isBusy={update.isPending}
            onSave={savePalette}
          />
        ) : (
          <>
            {palette.length > 0 && (
              <ul className="flex flex-wrap gap-2">
                {palette.map((color, i) => (
                  <li key={i} className="flex items-center gap-1.5 font-mono text-xs">
                    <span
                      aria-hidden
                      className="h-5 w-5 rounded border border-border"
                      style={{ background: color }}
                    />
                    {color}
                  </li>
                ))}
              </ul>
            )}
            <p className="text-xs text-muted-foreground">{t('organization.palette.adminOnly')}</p>
          </>
        )}
      </div>
    </section>
  );
}
