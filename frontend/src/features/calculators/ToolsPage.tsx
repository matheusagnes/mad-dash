/** /tools: links with campaign marks, and the accounts of who buys ads. Nothing leaves the browser. */
import { Check, Copy } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { readCell } from '@/features/dashboards/lib/sheet';
import { useCopy } from '@/lib/clipboard';
import { formatNumber } from '@/shared/blocks/format';
import type { BlockFormat } from '@/shared/blocks/types';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs';
import { CALCULATORS, type CalculatorName, resultsOf, type Unit } from './calculators';
import { marked, REQUIRED, tidy, type Utm, UTM_FIELDS } from './utm';

const NAMES = Object.keys(CALCULATORS) as CalculatorName[];

export function ToolsPage() {
  const { t } = useTranslation('tools');
  return (
    <div className="mx-auto max-w-4xl">
      <h1 className="text-xl font-bold">{t('title')}</h1>
      <p className="mb-6 max-w-prose text-sm text-muted-foreground">{t('subtitle')}</p>
      <Tabs defaultValue="utm">
        <TabsList className="h-auto flex-wrap justify-start">
          <TabsTrigger value="utm">{t('utm.title')}</TabsTrigger>
          {NAMES.map((name) => (
            <TabsTrigger key={name} value={name}>
              {t(`${name}.title`)}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="utm" className="pt-4">
          <UtmTool />
        </TabsContent>
        {NAMES.map((name) => (
          <TabsContent key={name} value={name} className="pt-4">
            <CalculatorTool name={name} />
          </TabsContent>
        ))}
      </Tabs>
    </div>
  );
}

const MEDIUMS = ['cpc', 'paid_social', 'social', 'email', 'referral', 'affiliate', 'display'];
const NO_UTM: Utm = { source: '', medium: '', campaign: '', term: '', content: '' };

function UtmTool() {
  const { t } = useTranslation('tools');
  const id = useId();
  const [addresses, setAddresses] = useState('');
  const [written, setWritten] = useState(NO_UTM);
  const [isTidy, setTidy] = useState(true);
  const { copied, copy } = useCopy();

  const utm = Object.fromEntries(
    UTM_FIELDS.map((field) => [field, isTidy ? tidy(written[field]) : written[field].trim()]),
  ) as Utm;
  const lines = addresses.split('\n').filter((line) => line.trim() !== '');
  const links = lines.map((line) => marked(line, utm));
  const wrong = lines.filter((_, at) => links[at] === null);
  const isReady = lines.length > 0 && REQUIRED.every((field) => utm[field] !== '');
  const good = links.filter((link) => link !== null);

  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-prose text-sm text-muted-foreground">{t('utm.hint')}</p>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-addresses`}>{t('utm.addresses')}</Label>
        <textarea
          id={`${id}-addresses`}
          rows={3}
          className="w-full rounded-md border border-input bg-background px-3 py-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          value={addresses}
          placeholder="https://example.com/"
          aria-describedby={wrong.length > 0 ? `${id}-wrong` : undefined}
          onChange={(event) => setAddresses(event.target.value)}
        />
        {wrong.length > 0 && (
          <p id={`${id}-wrong`} className="break-all text-xs text-destructive">
            {t('utm.wrong', { addresses: wrong.join(', ') })}
          </p>
        )}
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        {UTM_FIELDS.map((field) => (
          <div key={field} className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-${field}`}>
              {t(REQUIRED.includes(field) ? `utm.${field}` : 'utm.optional', {
                name: t(`utm.${field}`),
              })}
            </Label>
            <Input
              id={`${id}-${field}`}
              value={written[field]}
              maxLength={200}
              list={field === 'medium' ? `${id}-mediums` : undefined}
              aria-describedby={`${id}-${field}-hint`}
              onChange={(event) => setWritten({ ...written, [field]: event.target.value })}
            />
            <p id={`${id}-${field}-hint`} className="text-xs text-muted-foreground">
              {t(`utm.hints.${field}`, { open: '{{', close: '}}' })}
            </p>
          </div>
        ))}
        <datalist id={`${id}-mediums`}>
          {MEDIUMS.map((medium) => (
            <option key={medium} value={medium} />
          ))}
        </datalist>
      </div>
      <div className="flex items-start gap-2">
        <Checkbox
          id={`${id}-tidy`}
          checked={isTidy}
          onCheckedChange={(checked) => setTidy(checked === true)}
        />
        <Label htmlFor={`${id}-tidy`} className="font-normal leading-5">
          {t('utm.tidy')}
        </Label>
      </div>
      {isReady && good.length > 0 ? (
        <section className="flex flex-col gap-2" aria-label={t('utm.links')}>
          <pre className="whitespace-pre-wrap break-all rounded-md border border-border bg-muted p-3 text-sm">
            {good.join('\n')}
          </pre>
          <Button
            variant="outline"
            className="self-start"
            onClick={() =>
              void copy(good.join('\n')).then((done) => {
                if (!done) toast.error(t('utm.notCopied'));
              })
            }
          >
            {copied ? (
              <Check className="h-4 w-4" aria-hidden />
            ) : (
              <Copy className="h-4 w-4" aria-hidden />
            )}
            {t(copied ? 'utm.copied' : 'utm.copy', { count: good.length })}
          </Button>
        </section>
      ) : (
        <p className="text-sm text-muted-foreground">{t('utm.waiting')}</p>
      )}
    </div>
  );
}

const FORMATS: Record<Unit, BlockFormat> = {
  money: { kind: 'number', decimals: 2 },
  count: { kind: 'number', decimals: 0 },
  percent: { kind: 'percent', decimals: 2 },
  times: { kind: 'number', decimals: 2 },
  months: { kind: 'number', decimals: 1 },
};

/** A percent may come as 12 or as 12%. NaN is for what is no number, and for less than nothing. */
function readField(text: string, unit: Unit, locale: string): number {
  const value = readCell(unit === 'percent' ? text.replace(/%\s*$/, '') : text, locale);
  if (typeof value !== 'number' || value < 0) return NaN;
  return unit === 'percent' ? value / 100 : value;
}

function CalculatorTool({ name }: { name: CalculatorName }) {
  const { t, i18n } = useTranslation('tools');
  const id = useId();
  const { fields, results } = CALCULATORS[name];
  const [written, setWritten] = useState<Record<string, string>>({});
  const given = Object.fromEntries(
    fields.map((field) => [
      field.name,
      readField(written[field.name] ?? '', field.unit, i18n.language),
    ]),
  );
  const calculated = resultsOf(name, given);
  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-prose text-sm text-muted-foreground">{t(`${name}.hint`)}</p>
      <div className="grid gap-6 sm:grid-cols-2">
        <div className="flex flex-col gap-4">
          {fields.map((field) => {
            const isWrong =
              (written[field.name] ?? '').trim() !== '' && Number.isNaN(given[field.name]);
            return (
              <div key={field.name} className="flex flex-col gap-1.5">
                <Label htmlFor={`${id}-${field.name}`}>
                  {t(field.unit === 'percent' ? 'percent' : `fields.${field.name}`, {
                    name: t(`fields.${field.name}`),
                  })}
                </Label>
                <Input
                  id={`${id}-${field.name}`}
                  inputMode="decimal"
                  autoComplete="off"
                  value={written[field.name] ?? ''}
                  aria-invalid={isWrong || undefined}
                  aria-describedby={isWrong ? `${id}-${field.name}-wrong` : undefined}
                  onChange={(event) => setWritten({ ...written, [field.name]: event.target.value })}
                />
                {isWrong && (
                  <p id={`${id}-${field.name}-wrong`} className="text-xs text-destructive">
                    {t('wrong')}
                  </p>
                )}
              </div>
            );
          })}
        </div>
        <dl
          aria-live="polite"
          className="flex flex-col divide-y divide-border self-start rounded-lg border border-border bg-card px-4"
        >
          {results.map((result) => {
            const value = calculated[result.name];
            return (
              <div key={result.name} className="flex items-baseline justify-between gap-4 py-3">
                <dt className="text-sm">
                  {t(`results.${result.name}`)}
                  <span className="block text-xs text-muted-foreground">
                    {t(`meanings.${result.name}`)}
                  </span>
                </dt>
                <dd className="whitespace-nowrap font-semibold tabular-nums">
                  {value === null
                    ? '—'
                    : result.unit === 'times' || result.unit === 'months'
                      ? t(`units.${result.unit}`, {
                          value: formatNumber(value, FORMATS[result.unit]),
                        })
                      : formatNumber(value, FORMATS[result.unit])}
                </dd>
              </div>
            );
          })}
        </dl>
      </div>
    </div>
  );
}
