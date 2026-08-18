/**
 * Recent-conversations dropdown in the dock header.
 *
 * The list is fetched ONLY while the menu is open: the dock is mounted on
 * every studio screen, and a history request on every navigation would be pure
 * waste for a menu most sessions never open.
 *
 * Selecting a thread replays it through `resume()`, which refetches the
 * messages server-side — the summaries here carry no transcript.
 */
import { History, Loader2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import i18n from '@/app/i18n';
import { relativeTime } from '@/features/dashboards/lib/time';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { useConversations } from '../queries';

export function HistoryMenu({ onSelect }: { onSelect: (conversationId: string) => void }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const query = useConversations(open);
  const conversations = query.data ?? [];

  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="icon"
          className="h-8 w-8"
          aria-label={t('assistant:history.open')}
        >
          <History className="h-4 w-4" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="max-h-80 w-64 overflow-y-auto">
        <DropdownMenuLabel>{t('assistant:history.title')}</DropdownMenuLabel>
        <DropdownMenuSeparator />
        {query.isPending ? (
          <p className="flex items-center gap-1.5 px-2 py-1.5 text-xs text-muted-foreground">
            <Loader2 className="h-3 w-3 animate-spin" aria-hidden />
            {t('assistant:history.loading')}
          </p>
        ) : conversations.length === 0 ? (
          <p className="px-2 py-1.5 text-xs text-muted-foreground">{t('assistant:history.empty')}</p>
        ) : (
          conversations.map((conversation) => (
            <DropdownMenuItem
              key={conversation.id}
              className="flex flex-col items-start gap-0.5"
              onSelect={() => onSelect(conversation.id)}
            >
              <span className="w-full truncate text-xs">
                {conversation.title || t('assistant:history.untitled')}
              </span>
              <span className="text-[10px] text-muted-foreground">
                {relativeTime(conversation.updatedAt, i18n.language)}
              </span>
            </DropdownMenuItem>
          ))
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
