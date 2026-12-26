/**
 * Auto-insights ("Analisar com IA"): one click must OPEN the dock, pin the
 * context the prompt is about and dispatch exactly one turn — the whole point
 * of `sendAuto` over `prefill` is that the user does not press Enter.
 *
 * The transport is mocked (like chat-store.test.ts): this is about the flow,
 * not about SSE framing.
 */
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { useUiStore } from '@/app/ui-store';
import type { ChatRequest } from '../api';
import { useChatStore } from '../chat-store';
import { useInsightActions } from '../insights';
import type { AssistantEvent } from '../protocol';

const openChatStream = vi.fn();
vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>();
  return {
    ...actual,
    openChatStream: (request: ChatRequest) =>
      openChatStream(request) as AsyncGenerator<AssistantEvent>,
  };
});

const DATASET_ULID = '01jz0000000000000000000001';
const DS_ULID = '01jz0000000000000000000002';

/** A turn that answers with one text delta and finishes. */
function streamOf(events: AssistantEvent[] = [{ type: 'finish' }]) {
  return async function* generator() {
    for (const event of events) {
      await Promise.resolve();
      yield event;
    }
  };
}

/** Renders every trigger the hook exposes as a plain button. */
function Triggers() {
  const insights = useInsightActions();
  return (
    <div>
      <button
        type="button"
        disabled={insights.busy}
        onClick={() => insights.analyzeDataset({ ulid: DATASET_ULID, name: 'Vendas' })}
      >
        analyze-dataset
      </button>
      <button
        type="button"
        disabled={insights.busy}
        onClick={() =>
          insights.analyzeTable({
            name: 'orders',
            datasourceUlid: DS_ULID,
            datasourceName: 'Produção',
          })
        }
      >
        analyze-table
      </button>
      <button
        type="button"
        disabled={insights.busy}
        onClick={() => insights.analyzeForFirstDashboard()}
      >
        analyze-empty
      </button>
    </div>
  );
}

const sentMessages = () =>
  openChatStream.mock.calls.map((call) => (call[0] as ChatRequest).message);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  openChatStream.mockReset();
  openChatStream.mockImplementation(streamOf());
  useUiStore.setState({ assistantOpen: false });
  useChatStore.setState({
    conversationId: null,
    messages: [],
    streaming: false,
    pendingApprovals: [],
    error: null,
    context: null,
    model: null,
    lastUserMessage: null,
    prefillText: null,
    hydrating: false,
  });
});

describe('auto-insights — the dataset trigger', () => {
  it('opens the dock and sends the analysis prompt exactly once', async () => {
    const user = userEvent.setup();
    render(<Triggers />);

    expect(useUiStore.getState().assistantOpen).toBe(false);

    await user.click(screen.getByText('analyze-dataset'));

    expect(useUiStore.getState().assistantOpen).toBe(true);
    expect(openChatStream).toHaveBeenCalledTimes(1);

    const message = sentMessages()[0] ?? '';
    // The prompt names the model, carries its ulid, and asks for the dashboard.
    expect(message).toContain('Vendas');
    expect(message).toContain(DATASET_ULID);
    expect(message).toContain("Insights: Vendas");
    expect(message).toContain('4 a 6 análises');

    // It lands in the transcript as a normal user message (no composer draft).
    const { messages, prefillText, context } = useChatStore.getState();
    expect(messages[0].role).toBe('user');
    expect(prefillText).toBeNull();
    expect(context?.datasetUlid).toBe(DATASET_ULID);
  });

  it('does not dispatch a second turn while one is streaming', async () => {
    const user = userEvent.setup();
    // A stream that never resolves keeps `streaming` true.
    openChatStream.mockImplementation(async function* pending() {
      await new Promise(() => {});
      yield { type: 'finish' } as AssistantEvent;
    });

    render(<Triggers />);
    await user.click(screen.getByText('analyze-dataset'));

    expect(useChatStore.getState().streaming).toBe(true);
    // The trigger is disabled, and the store refuses anyway.
    expect(screen.getByText('analyze-dataset')).toBeDisabled();
    await useChatStore.getState().sendAuto('outra análise');
    expect(openChatStream).toHaveBeenCalledTimes(1);
  });
});

describe('auto-insights — the table and empty-state triggers', () => {
  it('asks for a model first when analysing a raw table', async () => {
    const user = userEvent.setup();
    render(<Triggers />);

    await user.click(screen.getByText('analyze-table'));

    const message = sentMessages()[0] ?? '';
    expect(message).toContain('orders');
    expect(message).toContain('Produção');
    expect(message).toContain(DS_ULID);
    expect(message).toContain('modelo semântico');
    // A raw table has no dataset yet — nothing may be pinned as one.
    expect(useChatStore.getState().context?.datasetUlid).toBeUndefined();
  });

  it('asks for a first dashboard from the dashboards empty state', async () => {
    const user = userEvent.setup();
    render(<Triggers />);

    await user.click(screen.getByText('analyze-empty'));

    expect(useUiStore.getState().assistantOpen).toBe(true);
    expect(sentMessages()[0]).toContain('primeiro dashboard');
  });
});

describe('auto-insights — the prompt templates follow the locale', () => {
  it('sends the English template to an English-locale user', async () => {
    await i18n.changeLanguage('en');
    const user = userEvent.setup();
    render(<Triggers />);

    await user.click(screen.getByText('analyze-dataset'));

    expect(sentMessages()[0]).toContain('Analyze the Vendas model');

    await i18n.changeLanguage('pt-BR');
  });
});
