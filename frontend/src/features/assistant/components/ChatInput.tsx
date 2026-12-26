/**
 * Composer.
 *
 * Keyboard contract (matches every chat UI the user already knows):
 *   Enter        → send
 *   Shift+Enter  → newline
 *   Esc          → abort the running stream (no-op otherwise)
 *
 * The textarea grows with its content up to a cap, then scrolls — the dock is
 * narrow and a runaway composer would eat the transcript.
 *
 * PREFILL: a dashboard cell's "Perguntar ao assistente" pushes text into the
 * store rather than into this component, because the dock may not be mounted
 * when the button is clicked. The composer drains that value on arrival
 * (`consumePrefill`) so re-opening the dock later does not resurrect it, and
 * puts the caret at the END so the user types their actual question after the
 * "Sobre o widget …:" preamble.
 */
import { Loader2, Send, Square } from 'lucide-react';
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { useChatStore } from '../chat-store';

const MAX_HEIGHT = 140;

export function ChatInput({
  streaming,
  disabled,
  held,
  onSend,
  onAbort,
}: {
  streaming: boolean;
  /** There is no account to ask with. */
  disabled?: boolean;
  /** Nothing is sent before the person can see who reads it. */
  held?: boolean;
  onSend: (message: string) => void;
  onAbort: () => void;
}) {
  const { t } = useTranslation();
  // Seeded from the store: the prefill may have been queued BEFORE this
  // composer existed (clicking a cell opens a closed dock), so mount has to
  // pick it up rather than wait for a change notification.
  const [value, setValue] = useState(() => useChatStore.getState().prefillText ?? '');
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);

  useEffect(() => {
    const focusEnd = (text: string) => {
      const textarea = textareaRef.current;
      if (textarea === null) return;
      textarea.focus();
      textarea.setSelectionRange(text.length, text.length);
    };

    const queued = useChatStore.getState().prefillText;
    if (queued !== null) {
      useChatStore.getState().consumePrefill();
      focusEnd(queued);
    }

    // Later prefills (the dock stays open, the user clicks another cell) come
    // through the subscription — a store listener, so nothing sets React state
    // from the effect body itself.
    return useChatStore.subscribe((state, previous) => {
      const text = state.prefillText;
      if (text === null || text === previous.prefillText) return;
      setValue(text);
      useChatStore.getState().consumePrefill();
      focusEnd(text);
    });
  }, []);

  // Auto-grow: reset to `auto` first so the box can also SHRINK on delete.
  useLayoutEffect(() => {
    const textarea = textareaRef.current;
    if (textarea === null) return;
    textarea.style.height = 'auto';
    textarea.style.height = `${Math.min(textarea.scrollHeight, MAX_HEIGHT)}px`;
  }, [value]);

  const submit = () => {
    const text = value.trim();
    if (text === '' || streaming || disabled || held) return;
    setValue('');
    onSend(text);
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === 'Escape' && streaming) {
      event.preventDefault();
      onAbort();
      return;
    }
    if (event.key === 'Enter' && !event.shiftKey) {
      event.preventDefault();
      submit();
    }
  };

  return (
    <div className="shrink-0 border-t border-border p-2">
      <div className="flex items-end gap-1.5">
        <textarea
          ref={textareaRef}
          value={value}
          onChange={(event) => setValue(event.target.value)}
          onKeyDown={handleKeyDown}
          rows={1}
          disabled={disabled}
          aria-label={t('assistant:composer.label')}
          placeholder={
            disabled
              ? t('assistant:composer.disabledPlaceholder')
              : t('assistant:composer.placeholder')
          }
          className="min-h-[36px] flex-1 resize-none rounded-md border border-input bg-background px-2.5 py-2 text-xs outline-none ring-offset-background placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50"
        />
        {streaming ? (
          <Button
            size="icon"
            variant="outline"
            className="h-9 w-9 shrink-0"
            onClick={onAbort}
            aria-label={t('assistant:composer.stop')}
          >
            <Square className="h-3.5 w-3.5" />
          </Button>
        ) : (
          <Button
            size="icon"
            className="h-9 w-9 shrink-0"
            onClick={submit}
            disabled={disabled || held || value.trim() === ''}
            aria-label={t('assistant:composer.send')}
          >
            <Send className="h-4 w-4" />
          </Button>
        )}
      </div>
      {streaming && (
        <p className="mt-1 flex items-center gap-1 text-[11px] text-muted-foreground">
          <Loader2 className="h-3 w-3 animate-spin" aria-hidden />
          {t('assistant:composer.streamingHint')}
        </p>
      )}
    </div>
  );
}
