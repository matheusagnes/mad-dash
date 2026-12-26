// Channel multi-select, shared by the subscription and alert forms.
//
// Additive by design: channels sit NEXT TO the email chips, never instead of
// them. A subscription may mail three addresses and post to #vendas, and the
// backend treats the two lists independently — so the control says "além dos
// e-mails acima" rather than pretending to be a destination switch.
//
// Offer enabled channels for new selections. Keep selected disabled channels
// visible so an author can remove a destination that stopped sending.
import { Mail, MessageCircle, MessageSquare, MessagesSquare, Send, Webhook } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Checkbox } from '@/shared/ui/checkbox';
import { Skeleton } from '@/shared/ui/skeleton';
import { useChannels } from '../queries';
import type { ChannelType } from '../types';

export const CHANNEL_ICONS: Record<ChannelType, typeof Mail> = {
  email: Mail,
  slack: MessageSquare,
  slack_app: MessageSquare,
  telegram: Send,
  discord: MessagesSquare,
  whatsapp: MessageCircle,
  webhook: Webhook,
};

interface Props {
  value: string[];
  onChange: (channels: string[]) => void;
  /** Distinguishes the checkboxes inside a dialog listing several forms. */
  idPrefix: string;
}

export function ChannelPicker({ value, onChange, idPrefix }: Props) {
  const { t } = useTranslation('channels');
  const query = useChannels();

  const channels = (query.data ?? []).filter(
    (channel) => channel.enabled || value.includes(channel.ulid),
  );

  const toggle = (ulid: string, checked: boolean) => {
    onChange(checked ? [...value, ulid] : value.filter((one) => one !== ulid));
  };

  return (
    <div className="space-y-1.5">
      <p className="text-xs font-medium">{t('picker.label')}</p>

      {query.isPending && <Skeleton className="h-10" />}

      {query.isError && <p className="text-[10px] text-destructive">{t('picker.loadFailed')}</p>}

      {query.isSuccess && channels.length === 0 && (
        <p className="text-[10px] text-muted-foreground">{t('picker.none')}</p>
      )}

      {channels.length > 0 && (
        <ul className="space-y-1">
          {channels.map((channel) => {
            const Icon = CHANNEL_ICONS[channel.type];
            const id = `${idPrefix}-channel-${channel.ulid}`;

            return (
              <li key={channel.ulid} className="flex items-center gap-2">
                <Checkbox
                  id={id}
                  checked={value.includes(channel.ulid)}
                  onCheckedChange={(checked) => toggle(channel.ulid, checked === true)}
                />
                <label htmlFor={id} className="flex min-w-0 flex-1 items-center gap-1.5 text-xs">
                  <Icon className="h-3 w-3 shrink-0 text-muted-foreground" aria-hidden="true" />
                  <span className="truncate font-medium">{channel.name}</span>
                  {!channel.enabled && (
                    <span className="shrink-0 text-amber-700 dark:text-amber-400">
                      {t('picker.disabled')}
                    </span>
                  )}
                  {channel.summary !== '' && (
                    <span className="truncate text-[10px] text-muted-foreground">
                      {channel.summary}
                    </span>
                  )}
                </label>
              </li>
            );
          })}
        </ul>
      )}

      <p className="text-[10px] text-muted-foreground">{t('picker.delivery')}</p>
    </div>
  );
}
