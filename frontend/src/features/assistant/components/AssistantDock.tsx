/**
 * The assistant dock — a full-height right rail in the StudioLayout, mounted
 * globally so the conversation survives navigation between screens.
 *
 * Responsibilities beyond rendering:
 * - hands the chat store the app QueryClient (tool results invalidate caches);
 * - keeps the store's page context in sync with the router, so "add this to
 *   the dashboard" resolves without the user naming it;
 * - resumes the thread this TAB was on (sessionStorage pointer) when it mounts
 *   with an empty transcript;
 * - gates the composer behind a configured BYOK key, with a CTA into the
 *   settings dialog when there is none.
 *
 * It returns null when closed: an unmounted dock costs nothing, and the
 * transcript lives in the store rather than in component state, so reopening
 * restores the conversation.
 */
import { useQueryClient } from '@tanstack/react-query';
import { MessageSquarePlus, Settings, X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useLocation } from 'react-router';
import { useUiStore } from '@/app/ui-store';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { CHANNELS, type ChatContext } from '../api';
import { useChatStore } from '../chat-store';
import { readStoredConversationId } from '../conversation-storage';
import { preloadMarkdown } from '../lib/markdown';
import { assistantKeys, useAssistantInfo, useCanAsk } from '../queries';
import { AiSettings } from './AiSettings';
import { AssistantIcon } from './AssistantIcon';
import { ChatInput } from './ChatInput';
import { ContextChip } from './ContextChip';
import { DockResizeHandle } from './DockResizeHandle';
import { HistoryMenu } from './HistoryMenu';
import { MessageList } from './MessageList';

/** Route → the entity the user is looking at (sent with every turn). */
export function contextFromPathname(pathname: string): ChatContext {
  const dashboard = /^\/dashboards\/([^/]+)/.exec(pathname);
  const dataset = /^\/models\/([^/]+)/.exec(pathname);
  return {
    route: pathname,
    ...(dashboard && dashboard[1] !== 'new' ? { dashboardUlid: dashboard[1] } : {}),
    ...(dataset && dataset[1] !== 'new' ? { datasetUlid: dataset[1] } : {}),
  };
}

/** Empty-state prompts. `needsDashboard` ones only make sense in context. */
const SUGGESTIONS: { key: string; needsDashboard: boolean }[] = [
  { key: 'connectors', needsDashboard: false },
  { key: 'widget', needsDashboard: false },
  { key: 'summarize', needsDashboard: true },
];
/** For a conversation about a channel. */
const OF_CHANNEL = ['result', 'compare', 'attention'];

export function AssistantDock() {
  const { t, i18n } = useTranslation();
  const open = useUiStore((state) => state.assistantOpen);
  const toggle = useUiStore((state) => state.toggleAssistant);
  const width = useUiStore((state) => state.assistantWidth);
  const location = useLocation();
  const queryClient = useQueryClient();
  const [settingsOpen, setSettingsOpen] = useState(false);

  const messages = useChatStore((state) => state.messages);
  const streaming = useChatStore((state) => state.streaming);
  const pendingApprovals = useChatStore((state) => state.pendingApprovals);
  const error = useChatStore((state) => state.error);
  const context = useChatStore((state) => state.context);
  const lastUserMessage = useChatStore((state) => state.lastUserMessage);
  const send = useChatStore((state) => state.send);
  const retry = useChatStore((state) => state.retry);
  const decide = useChatStore((state) => state.decide);
  const abort = useChatStore((state) => state.abort);
  const resume = useChatStore((state) => state.resume);
  const newConversation = useChatStore((state) => state.newConversation);
  const bindQueryClient = useChatStore((state) => state.bindQueryClient);
  const setContext = useChatStore((state) => state.setContext);
  const channel = useChatStore((state) => state.channel);
  const setChannel = useChatStore((state) => state.setChannel);

  const { canAsk, isPending: accountsPending } = useCanAsk(open);
  const about = useAssistantInfo(open);
  const info = about.data;
  const quota = info?.quota ?? null;

  // StrictMode double-invokes effects; the replay must be attempted once.
  const resumed = useRef(false);

  useEffect(() => {
    bindQueryClient(queryClient);
  }, [bindQueryClient, queryClient]);

  useEffect(() => {
    setContext(contextFromPathname(location.pathname));
  }, [location.pathname, setContext]);

  // Each answer takes one more from what is left of the month.
  useEffect(() => {
    if (open && !streaming) void queryClient.invalidateQueries({ queryKey: assistantKeys.info() });
  }, [open, streaming, queryClient]);

  // Opening the dock is the earliest reliable signal that an answer is coming;
  // fetching the markdown chunk now hides its latency behind the model's.
  useEffect(() => {
    if (open) preloadMarkdown();
  }, [open]);

  useEffect(() => {
    if (!open || resumed.current) return;
    const stored = readStoredConversationId();
    const { conversationId, messages: current } = useChatStore.getState();
    if (stored === null || conversationId !== null || current.length > 0) return;
    resumed.current = true;
    void resume(stored);
  }, [open, resume]);

  if (!open) return null;

  const empty = messages.length === 0 && pendingApprovals.length === 0;
  const suggestions = channel
    ? OF_CHANNEL.map((key) => `channels.${channel}.${key}`)
    : SUGGESTIONS.filter(
        ({ needsDashboard }) => !needsDashboard || context?.dashboardUlid !== undefined,
      ).map(({ key }) => `suggestions.${key}`);

  return (
    <aside
      // Below the desktop breakpoint the dock is not a rail at all: 320px of a
      // 390px screen is not a side panel, it is the screen. It goes
      // full-viewport there, and `!w-full` beats the inline width (which only
      // makes sense next to a canvas).
      className={cn(
        'relative flex shrink-0 flex-col border-l border-border bg-background',
        'max-lg:fixed max-lg:inset-0 max-lg:z-40 max-lg:!w-full max-lg:border-l-0',
      )}
      style={{ width }}
      aria-label={t('assistant:title')}
      data-testid="assistant-dock"
    >
      <DockResizeHandle />

      <header className="flex h-14 shrink-0 items-center gap-1 border-b border-border px-2">
        <AssistantIcon face={info} className="h-4 w-4" />
        <span className="flex-1 truncate text-sm font-semibold">
          {info?.name || t('assistant:title')}
        </span>
        <HistoryMenu onSelect={(id) => void resume(id)} />
        <Button
          variant="ghost"
          size="icon"
          className="h-11 w-11 lg:h-8 lg:w-8"
          aria-label={t('assistant:newConversation')}
          onClick={newConversation}
        >
          <MessageSquarePlus className="h-4 w-4" />
        </Button>
        <Button
          variant="ghost"
          size="icon"
          className="h-11 w-11 lg:h-8 lg:w-8"
          aria-label={t('assistant:settings.open')}
          onClick={() => setSettingsOpen(true)}
        >
          <Settings className="h-4 w-4" />
        </Button>
        <Button
          variant="ghost"
          size="icon"
          className="h-11 w-11 lg:h-8 lg:w-8"
          aria-label={t('assistant:close')}
          onClick={toggle}
        >
          <X className="h-4 w-4" />
        </Button>
      </header>

      {empty ? (
        <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-3 p-4 text-center">
          {!canAsk && !accountsPending ? (
            <>
              <p className="text-xs text-muted-foreground">{t('assistant:noKey.description')}</p>
              <Button size="sm" onClick={() => setSettingsOpen(true)}>
                {t('assistant:noKey.action')}
              </Button>
            </>
          ) : (
            <>
              <p className="text-sm font-semibold">{t('assistant:empty.title')}</p>
              <p className="text-xs text-muted-foreground">{t('assistant:empty.description')}</p>
              <div
                role="group"
                aria-label={t('assistant:channels.label')}
                className="flex flex-wrap justify-center gap-1"
              >
                {CHANNELS.map((name) => (
                  <Button
                    key={name}
                    size="sm"
                    variant={channel === name ? 'secondary' : 'ghost'}
                    aria-pressed={channel === name}
                    className="h-7 px-2 text-xs"
                    onClick={() => setChannel(channel === name ? null : name)}
                  >
                    {t(`assistant:channels.${name}.name`)}
                  </Button>
                ))}
              </div>
              <div className="flex flex-wrap justify-center gap-1.5" data-testid="suggestions">
                {suggestions.map((suggestion) => {
                  const label = t(`assistant:${suggestion}`);
                  return (
                    <button
                      key={suggestion}
                      type="button"
                      disabled={about.isPending}
                      className="rounded-full border border-border bg-muted/40 px-2.5 py-1 text-[11px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                      onClick={() => void send(label)}
                    >
                      {label}
                    </button>
                  );
                })}
              </div>
            </>
          )}
        </div>
      ) : (
        <MessageList
          messages={messages}
          pendingApprovals={pendingApprovals}
          streaming={streaming}
          onDecide={(id, approved) => void decide({ [id]: approved })}
        />
      )}

      {error !== null && (
        <div className="flex shrink-0 items-center gap-2 border-t border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
          <p className="min-w-0 flex-1">
            {t(`errors:${error.code}`, { defaultValue: t('errors:http.unexpected') })}
          </p>
          {lastUserMessage !== null && !streaming && error.code !== 'ai.limit_reached' && (
            <Button
              size="sm"
              variant="outline"
              className="h-6 shrink-0 px-2 text-[11px]"
              onClick={() => void retry()}
            >
              {t('assistant:error.retry')}
            </Button>
          )}
        </div>
      )}

      <div className="shrink-0 px-2 pt-1.5">
        <ContextChip context={context} />
        <p className="px-1 pt-1.5 text-[11px] text-muted-foreground" data-testid="assistant-notice">
          {info !== undefined
            ? t(info.readable ? 'assistant:notice.readable' : 'assistant:notice.counted')
            : about.isError && t('assistant:notice.unknown')}
          {quota !== null &&
            ` ${t('assistant:notice.quota', {
              count: quota.remaining,
              left: quota.remaining.toLocaleString(i18n.language),
              limit: quota.limit.toLocaleString(i18n.language),
            })}`}
        </p>
      </div>

      <ChatInput
        streaming={streaming}
        disabled={!canAsk && !accountsPending}
        held={about.isPending}
        onSend={(message) => void send(message)}
        onAbort={abort}
      />

      <AiSettings open={settingsOpen} onOpenChange={setSettingsOpen} />
    </aside>
  );
}
