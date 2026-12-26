/** A timeline inside of another site: the token, the sites that may show it, and what works now. */
import { Hash, Loader2 } from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { EmbedTokenList, TokenBadge } from '@/features/dashboards/components/EmbedTokenList';
import { Term } from '@/features/dashboards/components/LinkPanel';
import { OriginsField } from '@/features/dashboards/components/OriginsField';
import { SnippetBox } from '@/features/dashboards/components/SnippetBox';
import { TokenBasics } from '@/features/dashboards/components/TokenBasics';
import { embedSnippet, whereEmbedsAre } from '@/features/dashboards/lib/embed-snippet';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import {
  useCreateTimelineToken,
  useRevokeTimelineToken,
  useSaveTimelineSites,
  useTimelineSites,
  useTimelineTokens,
} from '../queries';

export function TimelineEmbed({
  ulid,
  customer,
  reader,
}: {
  ulid: string;
  /** Who it is for, or nothing for anybody. */
  customer: string;
  /** Where a person chooses that. */
  reader: ReactNode;
}) {
  const { t } = useTranslation('timelines');
  const [ttl, setTtl] = useState(3600);
  const [subject, setSubject] = useState('');
  const [numbers, setNumbers] = useState(false);
  const [snippet, setSnippet] = useState<{ text: string; customer: string } | null>(null);
  const create = useCreateTimelineToken(ulid);
  const tokens = useTimelineTokens(ulid);
  const revoke = useRevokeTimelineToken(ulid);

  const generate = () =>
    create.mutate(
      {
        ttl,
        numbers,
        ...(subject.trim() === '' ? {} : { subject: subject.trim() }),
        ...(customer === '' ? {} : { customerUlid: customer }),
      },
      {
        onSuccess: ({ token }) =>
          setSnippet({
            text: embedSnippet({ ...whereEmbedsAre(), timeline: ulid, token }),
            customer,
          }),
        onError: (error) => toast.error(errorText(error, t('dash:embedModal.error'))),
      },
    );

  return (
    <div className="space-y-4">
      {reader}
      <TokenBasics ttl={ttl} subject={subject} onTtl={setTtl} onSubject={setSubject} />
      <Term
        icon={<Hash aria-hidden className="h-3.5 w-3.5" />}
        title={t('dash:publicLink.numbers')}
        hint={t('dash:publicLink.numbersHint')}
      >
        <Switch
          aria-label={t('dash:publicLink.numbers')}
          checked={numbers}
          onCheckedChange={setNumbers}
        />
      </Term>
      <Button onClick={generate} disabled={create.isPending}>
        {create.isPending && <Loader2 className="h-4 w-4 animate-spin" />}
        {t('dash:embedModal.generate')}
      </Button>
      {/* The one of another customer would be copied for this one. */}
      {snippet && snippet.customer === customer && <SnippetBox snippet={snippet.text} />}
      <Sites ulid={ulid} />
      <EmbedTokenList
        tokens={tokens}
        revoke={revoke}
        badges={(token) =>
          token.numbers && <TokenBadge>{t('dash:embedModal.withNumbers')}</TokenBadge>
        }
      />
    </div>
  );
}

function Sites({ ulid }: { ulid: string }) {
  const { t } = useTranslation('timelines');
  const { data, isPending, isError, refetch } = useTimelineSites(ulid);
  const save = useSaveTimelineSites(ulid);

  if (isPending) return <Skeleton className="h-16" aria-hidden />;
  if (isError) {
    return (
      <div role="alert" className="flex items-center gap-2 text-xs">
        <span>{t('share.sitesFailed')}</span>
        <Button size="sm" variant="outline" className="h-7" onClick={() => void refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }
  return (
    <OriginsField
      hint={t('share.sitesHint')}
      origins={data.embedOrigins}
      disabled={save.isPending}
      onChange={(origins) =>
        save.mutate(origins, {
          onError: (error) => toast.error(errorText(error, t('share.sitesError'))),
        })
      }
    />
  );
}
