/**
 * Vercel AI SDK "data stream" protocol parser (the shape `laravel/ai` emits
 * via `StreamableAgentResponse->usingVercelDataProtocol()`).
 *
 * Each SSE frame is one JSON object with a `type` discriminator. This module
 * maps the parts we care about onto a small typed event union and IGNORES
 * everything else — new/unknown part types must never break the dock, so the
 * parser is deliberately tolerant (malformed JSON, missing fields and unknown
 * `type` values are all dropped silently).
 *
 * It is stateful on purpose: the wire protocol only carries `toolName`/`input`
 * on the *input* parts, while `tool-output-available` and
 * `tool-approval-request` reference the call by `toolCallId` alone. The parser
 * remembers the call metadata so consumers get self-contained events.
 */

export interface TextDeltaEvent {
  type: 'text-delta';
  /** Text part id — deltas with the same id accumulate into one bubble. */
  id: string;
  delta: string;
}

export interface ToolCallStartEvent {
  type: 'tool-call-start';
  toolCallId: string;
  toolName: string;
}

export interface ToolInputEvent {
  type: 'tool-input';
  toolCallId: string;
  toolName: string;
  input: unknown;
}

export interface ToolResultEvent {
  type: 'tool-result';
  toolCallId: string;
  toolName: string;
  output: unknown;
  /** Input the call was made with, when the stream carried it. */
  input?: unknown;
  isError: boolean;
}

export interface ToolDeniedEvent {
  type: 'tool-denied';
  toolCallId: string;
  toolName: string;
}

export interface ApprovalRequestEvent {
  type: 'approval-request';
  /** Key of the `decisions` map sent back to POST /ai/chat. */
  approvalId: string;
  toolCallId: string;
  toolName: string;
  args: unknown;
  /** Name of the resource, read from the database by the server. */
  subject?: string;
}

export interface ConversationEvent {
  type: 'conversation';
  conversationId: string;
}

export interface FinishEvent {
  type: 'finish';
  /** The last answer of the turn, as the history knows it. */
  messageId?: string;
}

export interface StreamErrorEvent {
  type: 'error';
  message: string;
}

export type AssistantEvent =
  | TextDeltaEvent
  | ToolCallStartEvent
  | ToolInputEvent
  | ToolResultEvent
  | ToolDeniedEvent
  | ApprovalRequestEvent
  | ConversationEvent
  | FinishEvent
  | StreamErrorEvent;

type Frame = Record<string, unknown>;

function str(value: unknown): string | null {
  return typeof value === 'string' && value !== '' ? value : null;
}

/** Per-call metadata, so output/approval parts can be enriched. */
interface CallInfo {
  toolName: string;
  input?: unknown;
}

export interface ProtocolParser {
  /** Maps ONE raw SSE data payload onto zero or more typed events. */
  push(raw: string): AssistantEvent[];
}

export function createProtocolParser(): ProtocolParser {
  const calls = new Map<string, CallInfo>();

  const nameOf = (toolCallId: string, explicit?: unknown): string =>
    str(explicit) ?? calls.get(toolCallId)?.toolName ?? 'unknown';

  const handle = (frame: Frame): AssistantEvent[] => {
    const type = str(frame.type);
    if (type === null) return [];

    switch (type) {
      // ── text ────────────────────────────────────────────────────────────
      case 'text-delta': {
        // `delta` is the v5 field; `textDelta` is the v4 spelling.
        const delta = typeof frame.delta === 'string' ? frame.delta : frame.textDelta;
        if (typeof delta !== 'string' || delta === '') return [];
        return [{ type: 'text-delta', id: str(frame.id) ?? 'text', delta }];
      }
      case 'text': {
        // Non-streaming text part (whole message at once).
        const text = typeof frame.text === 'string' ? frame.text : null;
        if (text === null || text === '') return [];
        return [{ type: 'text-delta', id: str(frame.id) ?? 'text', delta: text }];
      }

      // ── tool input ──────────────────────────────────────────────────────
      case 'tool-input-start': {
        const toolCallId = str(frame.toolCallId);
        const toolName = str(frame.toolName);
        if (toolCallId === null || toolName === null) return [];
        calls.set(toolCallId, { toolName });
        return [{ type: 'tool-call-start', toolCallId, toolName }];
      }
      case 'tool-input-available':
      case 'tool-call': {
        const toolCallId = str(frame.toolCallId);
        if (toolCallId === null) return [];
        const toolName = nameOf(toolCallId, frame.toolName);
        // v5 uses `input`, v4 used `args`.
        const input = 'input' in frame ? frame.input : frame.args;
        const known = calls.has(toolCallId);
        calls.set(toolCallId, { toolName, input });
        const events: AssistantEvent[] = [];
        // `tool-call` (v4) has no separate start part — synthesize one so the
        // UI can show the chip before the result lands.
        if (!known) events.push({ type: 'tool-call-start', toolCallId, toolName });
        events.push({ type: 'tool-input', toolCallId, toolName, input });
        return events;
      }

      // ── tool output ─────────────────────────────────────────────────────
      case 'tool-output-available':
      case 'tool-result': {
        const toolCallId = str(frame.toolCallId);
        if (toolCallId === null) return [];
        const toolName = nameOf(toolCallId, frame.toolName);
        const output = 'output' in frame ? frame.output : frame.result;
        const info = calls.get(toolCallId);
        return [
          {
            type: 'tool-result',
            toolCallId,
            toolName,
            output,
            input: info?.input,
            isError: frame.isError === true,
          },
        ];
      }
      case 'tool-output-error': {
        const toolCallId = str(frame.toolCallId);
        if (toolCallId === null) return [];
        const info = calls.get(toolCallId);
        return [
          {
            type: 'tool-result',
            toolCallId,
            toolName: nameOf(toolCallId, frame.toolName),
            output: str(frame.errorText) ?? frame.error,
            input: info?.input,
            isError: true,
          },
        ];
      }
      case 'tool-output-denied': {
        const toolCallId = str(frame.toolCallId);
        if (toolCallId === null) return [];
        return [
          { type: 'tool-denied', toolCallId, toolName: nameOf(toolCallId, frame.toolName) },
        ];
      }

      // ── human approval ──────────────────────────────────────────────────
      case 'tool-approval-request': {
        const toolCallId = str(frame.toolCallId);
        const approvalId = str(frame.approvalId) ?? toolCallId;
        if (approvalId === null) return [];
        const info = toolCallId === null ? undefined : calls.get(toolCallId);
        return [
          {
            type: 'approval-request',
            approvalId,
            toolCallId: toolCallId ?? approvalId,
            toolName: str(frame.toolName) ?? info?.toolName ?? 'unknown',
            args: 'input' in frame ? frame.input : (info?.input ?? frame.args),
            subject: str(frame.subject) ?? undefined,
          },
        ];
      }

      // ── lifecycle ───────────────────────────────────────────────────────
      case 'finish':
      case 'finish-message':
        return [{ type: 'finish', messageId: str(frame.messageId) ?? undefined }];
      case 'error': {
        const message = str(frame.errorText) ?? str(frame.error) ?? str(frame.message);
        return [{ type: 'error', message: message ?? 'stream error' }];
      }
      default: {
        // Custom data parts: only the conversation handshake matters to us.
        if (type.startsWith('data-')) {
          const data = frame.data;
          if (data !== null && typeof data === 'object') {
            const bag = data as Frame;
            const conversationId = str(bag.conversationId) ?? str(bag.id);
            if (conversationId !== null && type === 'data-conversation') {
              return [{ type: 'conversation', conversationId }];
            }
          }
        }
        // start / start-step / finish-step / reasoning-* / source-* / file /
        // anything the SDK adds later: ignored on purpose.
        return [];
      }
    }
  };

  return {
    push(raw) {
      let frame: unknown;
      try {
        frame = JSON.parse(raw);
      } catch {
        return []; // malformed frame — drop it, keep the stream alive
      }
      if (frame === null || typeof frame !== 'object' || Array.isArray(frame)) return [];
      return handle(frame as Frame);
    },
  };
}

/**
 * Convenience wrapper: raw SSE payload strings in, typed events out.
 * Keeps the stateful parser instance alive for the whole stream.
 */
export async function* parseAssistantStream(
  frames: AsyncIterable<string>,
): AsyncGenerator<AssistantEvent, void, undefined> {
  const parser = createProtocolParser();
  for await (const raw of frames) {
    for (const event of parser.push(raw)) yield event;
  }
}
