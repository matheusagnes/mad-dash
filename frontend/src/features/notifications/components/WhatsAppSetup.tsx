import { Check, Copy } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useCopy } from '@/lib/clipboard';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { useWhatsApp } from '../queries';

function Copied({ label, value }: { label: string; value: string }) {
  const { t } = useTranslation('channels');
  const { copied, copy } = useCopy();
  return (
    <div className="space-y-1">
      <p className="text-[11px] font-medium">{label}</p>
      <div className="flex items-center gap-2">
        <Input
          readOnly
          aria-label={label}
          className="h-8 font-mono text-[11px]"
          value={value}
          onFocus={(e) => e.currentTarget.select()}
        />
        <Button
          variant="outline"
          size="sm"
          aria-label={t('whatsapp.setup.copy', { what: label })}
          onClick={() => void copy(value)}
        >
          {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
        </Button>
      </div>
    </div>
  );
}

/** What is left to do at Meta, until the service reaches this server. Then, how many messages left today. */
export function WhatsAppSetup({ ulid }: { ulid: string }) {
  const { t } = useTranslation('channels');
  const query = useWhatsApp(ulid);

  if (query.isPending) return <Skeleton className="h-8" />;
  if (query.isError) {
    return <p className="text-[11px] text-destructive">{t('whatsapp.setup.failed')}</p>;
  }
  const { heard, callbackUrl, verifyToken, sentToday, dailyLimit, people } = query.data;
  const stopped = people.filter((person) => person.stopped).length;

  if (heard) {
    return (
      <p className="text-[11px] text-muted-foreground">
        {t('whatsapp.today', { sent: sentToday, limit: dailyLimit })}
        {stopped > 0 && ` · ${t('whatsapp.stopped', { count: stopped })}`}
      </p>
    );
  }

  return (
    <div className="space-y-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-3">
      <p className="text-xs font-medium">{t('whatsapp.setup.title')}</p>
      <ol className="list-decimal space-y-1 pl-4 text-[11px]">
        <li>{t('whatsapp.setup.open')}</li>
        <li>{t('whatsapp.setup.paste')}</li>
        <li>{t('whatsapp.setup.subscribe')}</li>
        <li>{t('whatsapp.setup.test')}</li>
      </ol>
      <Copied label={t('whatsapp.setup.url')} value={callbackUrl} />
      <Copied label={t('whatsapp.setup.token')} value={verifyToken} />
      <Button variant="outline" size="sm" onClick={() => void query.refetch()}>
        {t('whatsapp.setup.again')}
      </Button>
    </div>
  );
}
