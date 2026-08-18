/**
 * Three pulsing dots — the "the model is thinking" row.
 *
 * CSS only (Tailwind's `animate-pulse` with staggered negative delays), so it
 * costs no timers and no re-renders while the SSE turn is still silent. It is
 * announced as a live region with the localized text so screen readers get a
 * sentence instead of three decorative spans.
 */
import { useTranslation } from 'react-i18next';

const DELAYS = ['0ms', '160ms', '320ms'];

export function TypingIndicator() {
  const { t } = useTranslation();

  return (
    <span
      className="inline-flex items-center gap-1 py-1"
      role="status"
      aria-label={t('assistant:typing')}
      data-testid="typing-indicator"
    >
      {DELAYS.map((delay) => (
        <span
          key={delay}
          className="h-1.5 w-1.5 animate-pulse rounded-full bg-muted-foreground/70"
          style={{ animationDelay: delay, animationDuration: '1s' }}
          aria-hidden
        />
      ))}
    </span>
  );
}
