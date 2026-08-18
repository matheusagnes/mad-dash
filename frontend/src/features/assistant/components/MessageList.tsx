/**
 * Scrolling transcript.
 *
 * Autoscroll rule: follow the stream ONLY while the user is already parked at
 * the bottom. Scrolling up to re-read an earlier answer must not be yanked
 * back by the next text delta — so the viewport's distance from the bottom is
 * sampled on every scroll and drives whether we stick.
 */
import { useEffect, useRef } from 'react';
import { ScrollArea } from '@/shared/ui/scroll-area';
import type { ChatMessage, PendingApproval } from '../chat-store';
import { ApprovalCard } from './ApprovalCard';
import { MessageBubble } from './MessageBubble';

/** Under this many px from the bottom counts as "following the stream". */
const STICK_THRESHOLD = 64;

export function MessageList({
  messages,
  pendingApprovals,
  streaming,
  onDecide,
}: {
  messages: ChatMessage[];
  pendingApprovals: PendingApproval[];
  streaming: boolean;
  onDecide: (id: string, approved: boolean) => void;
}) {
  const rootRef = useRef<HTMLDivElement | null>(null);
  const stick = useRef(true);

  // Radix owns the scrollable element; it is tagged with this attribute.
  const viewportOf = (): HTMLElement | null =>
    rootRef.current?.querySelector<HTMLElement>('[data-radix-scroll-area-viewport]') ?? null;

  useEffect(() => {
    const viewport = viewportOf();
    if (viewport === null) return;
    const onScroll = () => {
      stick.current =
        viewport.scrollHeight - viewport.scrollTop - viewport.clientHeight < STICK_THRESHOLD;
    };
    viewport.addEventListener('scroll', onScroll, { passive: true });
    return () => viewport.removeEventListener('scroll', onScroll);
  }, []);

  // Content signature: every delta changes it, so the effect runs per token.
  const signature = messages
    .map((message) =>
      message.parts
        .map((part) => (part.kind === 'text' ? part.text.length : part.status))
        .join(','),
    )
    .join('|');

  useEffect(() => {
    if (!stick.current) return;
    const viewport = viewportOf();
    if (viewport === null) return;
    viewport.scrollTop = viewport.scrollHeight;
  }, [signature, pendingApprovals.length]);

  return (
    <ScrollArea ref={rootRef} className="min-h-0 flex-1">
      <div className="flex flex-col gap-3 p-3" data-testid="message-list">
        {messages.map((message, index) => (
          <MessageBubble
            key={message.id}
            message={message}
            streaming={streaming && index === messages.length - 1}
          />
        ))}
        {pendingApprovals.map((approval) => (
          <ApprovalCard
            key={approval.id}
            approval={approval}
            disabled={streaming}
            onDecide={onDecide}
          />
        ))}
      </div>
    </ScrollArea>
  );
}
