/**
 * Conversation replay: `GET /ai/conversations/{id}` → the same `ChatMessage[]`
 * the SSE stream would have produced.
 *
 * Why this is not just "map content to text": a stored assistant turn carries
 * BOTH the prose and the tool trail (`toolCalls`/`toolResults`), and the dock
 * draws them as interleaved parts. Replay puts the tool chips FIRST and the
 * prose after, because that is the order they happened in — the model calls
 * tools, then writes the answer about what it found.
 *
 * Everything here is pure so it can be unit-tested in the node project; the
 * storage side effects live in `conversation-storage.ts`.
 */
import type { ConversationDetail, ConversationMessage } from './api';
import type { ChatMessage, MessagePart, PendingApproval, ToolPart } from './chat-store';

/** Roles the transcript can draw. `system`/`tool` rows are bookkeeping. */
const RENDERABLE = ['user', 'assistant'] as const;

function isRenderable(role: string): role is (typeof RENDERABLE)[number] {
  return (RENDERABLE as readonly string[]).includes(role);
}

/**
 * How a call of the past ended. One without a result never ran: it still waits
 * for an approval, which looks as it did live, or the approval did not come.
 */
function statusOf(output: unknown, waits: boolean): ToolPart['status'] {
  if (output === undefined) return waits ? 'running' : 'denied';
  if (output === null || typeof output !== 'object') return 'done';
  if ('denied' in output) return 'denied';
  return 'error' in output ? 'error' : 'done';
}

/** Tool parts for one stored message. Results are matched to calls by id. */
function toolPartsOf(message: ConversationMessage, waiting: Set<string>): ToolPart[] {
  const outputs = new Map<string, unknown>();
  for (const result of message.toolResults ?? []) {
    if (typeof result?.id === 'string' && result.id !== '') outputs.set(result.id, result.output);
  }

  const parts: ToolPart[] = [];
  for (const call of message.toolCalls ?? []) {
    if (typeof call?.id !== 'string' || call.id === '') continue;
    parts.push({
      kind: 'tool',
      id: call.id,
      toolName: typeof call.name === 'string' && call.name !== '' ? call.name : 'unknown',
      status: statusOf(outputs.get(call.id), waiting.has(call.id)),
      input: call.arguments,
      output: outputs.get(call.id),
    });
  }
  return parts;
}

/**
 * Replays a stored conversation. Messages that would render as nothing (no
 * prose AND no tool calls — e.g. an empty approval bookkeeping row) are
 * dropped rather than leaving blank bubbles in the transcript.
 */
export function messagesFromConversation(detail: ConversationDetail): ChatMessage[] {
  const messages: ChatMessage[] = [];
  const waiting = new Set((detail.pendingApprovals ?? []).map((call) => call.id));

  (detail.messages ?? []).forEach((message, index) => {
    if (!isRenderable(message.role)) return;

    const text = typeof message.content === 'string' ? message.content.trim() : '';
    const tools = message.role === 'assistant' ? toolPartsOf(message, waiting) : [];
    if (text === '' && tools.length === 0) return;

    // Local ids must not collide with the live stream's `a-1`/`u-1` counter.
    const id = typeof message.id === 'string' && message.id !== '' ? message.id : `h-${index}`;
    const parts: MessagePart[] = [...tools];
    if (text !== '') parts.push({ kind: 'text', id: `${id}-t`, text });

    messages.push({
      id: `h:${id}`,
      role: message.role,
      parts,
      ...(message.role === 'assistant' && message.id
        ? { answerId: message.id, rating: message.rating ?? null }
        : {}),
    });
  });

  return messages;
}

/** The cards of what still waits, as the stream of the turn would have made them. */
export function approvalsFromConversation(detail: ConversationDetail): PendingApproval[] {
  return (detail.pendingApprovals ?? []).map((call) => ({
    id: call.id,
    toolName: call.name,
    args: call.arguments,
    subject: call.subject,
    unavailable: call.unavailable,
  }));
}

/** Last thing the user typed in a replayed thread — seeds the retry action. */
export function lastUserMessageOf(messages: ChatMessage[]): string | null {
  for (let i = messages.length - 1; i >= 0; i -= 1) {
    if (messages[i].role !== 'user') continue;
    const text = messages[i].parts
      .filter((part) => part.kind === 'text')
      .map((part) => part.text)
      .join('\n')
      .trim();
    if (text !== '') return text;
  }
  return null;
}
