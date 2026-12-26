import { fireEvent, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { useUiStore } from '@/app/ui-store';
import { setupTestServer } from '@/test/msw';
import type { AssistantInfo, LlmAccount } from '../api';
import { resetChatIds, useChatStore, type ChatMessage } from '../chat-store';
import { AssistantDock, contextFromPathname } from '../components/AssistantDock';
import { accountsOf, openRouter, renderWithProviders } from './test-utils';

const server = setupTestServer();

const WITH_KEY = accountsOf({ openrouter: openRouter });
const WITHOUT_KEY = accountsOf();

const INFO: AssistantInfo = { readable: false, sharedKey: false, quota: null, period: '2026-12' };

function keyHandler(entries: LlmAccount[], info: Partial<AssistantInfo> = {}) {
  server.use(
    http.get('*/api/v1/me/llm-keys', () => HttpResponse.json({ data: entries })),
    http.get('*/api/v1/ai/assistant', () => HttpResponse.json({ data: { ...INFO, ...info } })),
  );
}

/**
 * The context chip resolves the open dashboard/model NAME, so any dock render
 * on an entity route now issues those lookups. MSW is configured to fail on an
 * unhandled request, hence these blanket handlers.
 */
function contextHandlers({ dashboard = 'Sales Demo' }: { dashboard?: string } = {}) {
  server.use(
    http.get('*/api/v1/dashboards/:ulid', ({ params }) =>
      HttpResponse.json({ data: { ulid: params.ulid, name: dashboard, layout: [], filters: [] } }),
    ),
    http.get('*/api/v1/datasets/:ulid', ({ params }) =>
      HttpResponse.json({ data: { ulid: params.ulid, name: 'Vendas' } }),
    ),
    http.get('*/api/v1/widgets/:ulid', ({ params }) =>
      HttpResponse.json({ data: { ulid: params.ulid, name: 'Receita' } }),
    ),
  );
}

function seedMessages(messages: ChatMessage[]) {
  useChatStore.setState({ messages });
}

beforeAll(async () => {
  // Opening the dock asks for the markdown chunk. Compiling it stops everything else, for
  // longer than a query waits on a busy machine, so it happens before the first test.
  await import('../lib/markdown-renderer');
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  resetChatIds();
  window.sessionStorage.clear();
  useUiStore.setState({ assistantOpen: true, assistantWidth: 320 });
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
  contextHandlers();
});

describe('AssistantDock', () => {
  it('renders nothing while the dock is closed', () => {
    useUiStore.setState({ assistantOpen: false });
    keyHandler(WITH_KEY);
    renderWithProviders(<AssistantDock />);
    expect(screen.queryByTestId('assistant-dock')).not.toBeInTheDocument();
  });

  it('shows the configure-key CTA and disables the composer without a key', async () => {
    keyHandler(WITHOUT_KEY);
    renderWithProviders(<AssistantDock />);

    // Asking by role over and over is slow in jsdom, and would delay what it waits for.
    await screen.findByText('Configurar chave');
    expect(screen.getByRole('button', { name: 'Configurar chave' })).toBeInTheDocument();
    expect(screen.getByLabelText('Mensagem para o assistente')).toBeDisabled();
  });

  it('shows the neutral empty state once a key exists', async () => {
    keyHandler(WITH_KEY);
    renderWithProviders(<AssistantDock />);

    expect(await screen.findByText('Como posso ajudar?')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Configurar chave' })).not.toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByLabelText('Mensagem para o assistente')).not.toBeDisabled(),
    );
  });

  it('renders the transcript with markdown text and a tool chip', async () => {
    keyHandler(WITH_KEY);
    seedMessages([
      { id: 'u1', role: 'user', parts: [{ kind: 'text', id: 'u', text: 'crie uma análise' }] },
      {
        id: 'a1',
        role: 'assistant',
        parts: [
          { kind: 'text', id: 't1', text: 'Pronto, **feito**.' },
          { kind: 'tool', id: 'c1', toolName: 'create_widget', status: 'done' },
        ],
      },
    ]);
    renderWithProviders(<AssistantDock />);

    expect(screen.getByText('crie uma análise')).toBeInTheDocument();
    // The markdown pipeline is code-split: the raw text is on screen for a moment.
    expect((await screen.findByText('feito')).tagName).toBe('STRONG');
    expect(await screen.findByText('Análise criada')).toBeInTheDocument();
  });

  it('shows a running tool chip with its localized label', () => {
    keyHandler(WITH_KEY);
    seedMessages([
      {
        id: 'a1',
        role: 'assistant',
        parts: [{ kind: 'tool', id: 'c1', toolName: 'create_dashboard', status: 'running' }],
      },
    ]);
    renderWithProviders(<AssistantDock />);
    expect(screen.getByText('Criando dashboard…')).toBeInTheDocument();
  });

  it('renders the approval card and reports the verdict through decide()', async () => {
    keyHandler(WITH_KEY);
    const decide = vi.fn(() => Promise.resolve());
    useChatStore.setState({
      pendingApprovals: [
        { id: 'ap-1', toolName: 'delete_widget', args: { ulid: 'W1' }, subject: 'Vendas por região' },
      ],
      decide,
    });
    renderWithProviders(<AssistantDock />);

    expect(screen.getByTestId('approval-card')).toBeInTheDocument();
    expect(screen.getByText('Excluindo análise…')).toBeInTheDocument();
    expect(screen.getByText('ulid: W1')).toBeInTheDocument();
    expect(screen.getByText('Vendas por região')).toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'Aprovar' }));
    expect(decide).toHaveBeenCalledWith({ 'ap-1': true });

    await userEvent.click(screen.getByRole('button', { name: 'Rejeitar' }));
    expect(decide).toHaveBeenLastCalledWith({ 'ap-1': false });
  });

  it('renders a stream error through the errors namespace', async () => {
    keyHandler(WITH_KEY);
    useChatStore.setState({ error: { code: 'ai.key_required', message: 'raw' } });
    renderWithProviders(<AssistantDock />);
    expect(
      await screen.findByText('Configure uma chave de IA para usar o assistente.'),
    ).toBeInTheDocument();
  });

  it('closes the dock from the header X', async () => {
    keyHandler(WITH_KEY);
    renderWithProviders(<AssistantDock />);
    await userEvent.click(screen.getByRole('button', { name: 'Fechar assistente' }));
    expect(useUiStore.getState().assistantOpen).toBe(false);
  });

  it('sends on Enter and keeps Shift+Enter as a newline', async () => {
    keyHandler(WITH_KEY);
    const send = vi.fn(() => Promise.resolve());
    useChatStore.setState({ send });
    renderWithProviders(<AssistantDock />);

    const composer = await screen.findByLabelText('Mensagem para o assistente');
    await waitFor(() => expect(composer).not.toBeDisabled());

    await userEvent.type(composer, 'linha{Shift>}{Enter}{/Shift}mais');
    expect(send).not.toHaveBeenCalled();

    await userEvent.type(composer, '{Enter}');
    expect(send).toHaveBeenCalledWith('linha\nmais');
  });

  it('aborts the stream on Esc while streaming', async () => {
    keyHandler(WITH_KEY);
    const abort = vi.fn();
    useChatStore.setState({ streaming: true, abort });
    renderWithProviders(<AssistantDock />);

    const composer = await screen.findByLabelText('Mensagem para o assistente');
    await userEvent.type(composer, '{Escape}');
    expect(abort).toHaveBeenCalled();
  });

  it('pushes the current page context into the store', async () => {
    keyHandler(WITH_KEY);
    renderWithProviders(<AssistantDock />, { route: '/dashboards/01JZ0000000000000000000001/edit' });
    await waitFor(() =>
      expect(useChatStore.getState().context).toEqual({
        route: '/dashboards/01JZ0000000000000000000001/edit',
        dashboardUlid: '01JZ0000000000000000000001',
      }),
    );
  });
});

describe('contextFromPathname', () => {
  it('extracts the dashboard and dataset in scope', () => {
    expect(contextFromPathname('/dashboards/D1')).toEqual({ route: '/dashboards/D1', dashboardUlid: 'D1' });
    expect(contextFromPathname('/models/M1')).toEqual({ route: '/models/M1', datasetUlid: 'M1' });
  });

  it('ignores the creation routes and plain lists', () => {
    expect(contextFromPathname('/models/new')).toEqual({ route: '/models/new' });
    expect(contextFromPathname('/widgets')).toEqual({ route: '/widgets' });
  });
});

describe('AssistantDock — resizable rail', () => {
  it('renders at the persisted width with a drag handle', async () => {
    keyHandler(WITH_KEY);
    useUiStore.setState({ assistantWidth: 460 });
    renderWithProviders(<AssistantDock />);

    const dock = await screen.findByTestId('assistant-dock');
    expect(dock).toHaveStyle({ width: '460px' });
    // The fixed-width class is gone — the style attribute owns the width now.
    expect(dock.className).not.toContain('w-[300px]');

    const handle = screen.getByTestId('assistant-resize-handle');
    expect(handle).toHaveAttribute('role', 'separator');
    expect(handle.className).toContain('cursor-col-resize');
  });

  it('follows a pointer drag, growing as the handle moves left', () => {
    keyHandler(WITH_KEY);
    useUiStore.setState({ assistantWidth: 320 });
    renderWithProviders(<AssistantDock />);

    const handle = screen.getByTestId('assistant-resize-handle');
    fireEvent.pointerDown(handle, { button: 0, pointerId: 1, clientX: 1000 });
    // Dragging LEFT must widen the right rail.
    fireEvent.pointerMove(handle, { pointerId: 1, clientX: 900 });
    expect(useUiStore.getState().assistantWidth).toBe(420);

    fireEvent.pointerMove(handle, { pointerId: 1, clientX: 1040 });
    expect(useUiStore.getState().assistantWidth).toBe(280);

    // Past the bounds the width clamps instead of collapsing the dock.
    fireEvent.pointerMove(handle, { pointerId: 1, clientX: 2000 });
    expect(useUiStore.getState().assistantWidth).toBe(280);
    fireEvent.pointerMove(handle, { pointerId: 1, clientX: -2000 });
    expect(useUiStore.getState().assistantWidth).toBe(640);

    fireEvent.pointerUp(handle, { pointerId: 1 });
    // The drag is over: a stray move no longer moves the edge.
    fireEvent.pointerMove(handle, { pointerId: 1, clientX: 500 });
    expect(useUiStore.getState().assistantWidth).toBe(640);
  });

  it('resets to the default width on double-click', async () => {
    keyHandler(WITH_KEY);
    useUiStore.setState({ assistantWidth: 600 });
    renderWithProviders(<AssistantDock />);

    await userEvent.dblClick(screen.getByTestId('assistant-resize-handle'));
    expect(useUiStore.getState().assistantWidth).toBe(320);
  });
});

describe('AssistantDock — page context chip', () => {
  it('names the open dashboard', async () => {
    keyHandler(WITH_KEY);
    renderWithProviders(<AssistantDock />, { route: '/dashboards/01JZ0000000000000000000001' });

    expect(await screen.findByText('Dashboard: Sales Demo')).toBeInTheDocument();
  });

  it('names the open model', async () => {
    keyHandler(WITH_KEY);
    renderWithProviders(<AssistantDock />, { route: '/models/01JZ0000000000000000000002' });

    expect(await screen.findByText('Modelo: Vendas')).toBeInTheDocument();
  });

  it('falls back to the generic page label elsewhere', async () => {
    keyHandler(WITH_KEY);
    renderWithProviders(<AssistantDock />, { route: '/connections' });

    expect(await screen.findByText('Conexões')).toBeInTheDocument();
  });
});

describe('AssistantDock — empty-state suggestions', () => {
  it('offers the two context-free prompts and sends the clicked one', async () => {
    keyHandler(WITH_KEY);
    const send = vi.fn(() => Promise.resolve());
    useChatStore.setState({ send });
    renderWithProviders(<AssistantDock />, { route: '/widgets' });

    expect(await screen.findByRole('button', { name: 'Quais conectores temos?' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Resuma este dashboard' })).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'Crie uma análise para mim' }));
    expect(send).toHaveBeenCalledWith('Crie uma análise para mim');
  });

  it('adds the dashboard prompt only when a dashboard is in context', async () => {
    keyHandler(WITH_KEY);
    renderWithProviders(<AssistantDock />, { route: '/dashboards/01JZ0000000000000000000001' });

    expect(await screen.findByRole('button', { name: 'Resuma este dashboard' })).toBeInTheDocument();
  });
});

describe('AssistantDock — streaming UX', () => {
  it('swaps the send button for a stop button while streaming', async () => {
    keyHandler(WITH_KEY);
    const abort = vi.fn();
    useChatStore.setState({ streaming: true, abort });
    renderWithProviders(<AssistantDock />);

    expect(screen.queryByRole('button', { name: 'Enviar' })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Parar' }));
    expect(abort).toHaveBeenCalled();
  });

  it('shows the typing indicator until the first part arrives', () => {
    keyHandler(WITH_KEY);
    useChatStore.setState({
      streaming: true,
      messages: [
        { id: 'u1', role: 'user', parts: [{ kind: 'text', id: 'u', text: 'oi' }] },
        { id: 'a1', role: 'assistant', parts: [] },
      ],
    });
    renderWithProviders(<AssistantDock />);

    expect(screen.getByTestId('typing-indicator')).toBeInTheDocument();
  });

  it('drops the indicator as soon as a token lands', () => {
    keyHandler(WITH_KEY);
    useChatStore.setState({
      streaming: true,
      messages: [
        { id: 'a1', role: 'assistant', parts: [{ kind: 'text', id: 't', text: 'Cri' }] },
      ],
    });
    renderWithProviders(<AssistantDock />);

    expect(screen.queryByTestId('typing-indicator')).not.toBeInTheDocument();
  });
});

describe('AssistantDock — error recovery', () => {
  it('offers a retry that re-sends the last user message', async () => {
    keyHandler(WITH_KEY);
    const retry = vi.fn(() => Promise.resolve());
    useChatStore.setState({
      error: { code: 'ai.stream_failed', message: 'boom' },
      lastUserMessage: 'crie uma análise',
      retry,
    });
    renderWithProviders(<AssistantDock />);

    await userEvent.click(await screen.findByRole('button', { name: 'Tentar novamente' }));
    expect(retry).toHaveBeenCalled();
  });

  it('hides the retry when there is nothing to re-send', async () => {
    keyHandler(WITH_KEY);
    useChatStore.setState({ error: { code: 'ai.key_required', message: 'x' } });
    renderWithProviders(<AssistantDock />);

    await screen.findByText('Configure uma chave de IA para usar o assistente.');
    expect(screen.queryByRole('button', { name: 'Tentar novamente' })).not.toBeInTheDocument();
  });
});

describe('AssistantDock — conversation history', () => {
  it('resumes the thread stored for this tab on mount', async () => {
    keyHandler(WITH_KEY);
    window.sessionStorage.setItem('md.assistant.conversation', 'conv-7');
    server.use(
      http.get('*/api/v1/ai/conversations/conv-7', () =>
        HttpResponse.json({
          data: {
            id: 'conv-7',
            messages: [{ id: 'm1', role: 'assistant', content: 'De onde paramos.' }],
          },
        }),
      ),
    );

    renderWithProviders(<AssistantDock />);

    expect(await screen.findByText('De onde paramos.')).toBeInTheDocument();
    await waitFor(() => expect(useChatStore.getState().conversationId).toBe('conv-7'));
  });

  it('clears the stored pointer when the thread is gone', async () => {
    keyHandler(WITH_KEY);
    window.sessionStorage.setItem('md.assistant.conversation', 'conv-gone');
    server.use(
      http.get('*/api/v1/ai/conversations/conv-gone', () =>
        HttpResponse.json(
          { error: { code: 'ai.conversation_not_found', message: 'gone' } },
          { status: 404 },
        ),
      ),
    );

    renderWithProviders(<AssistantDock />);

    await waitFor(() =>
      expect(window.sessionStorage.getItem('md.assistant.conversation')).toBeNull(),
    );
    expect(screen.getByText('Como posso ajudar?')).toBeInTheDocument();
  });

  it('lists recent conversations and loads the selected one', async () => {
    keyHandler(WITH_KEY);
    server.use(
      http.get('*/api/v1/ai/conversations', () =>
        HttpResponse.json({
          data: [{ id: 'conv-3', title: 'Vendas por país', updatedAt: new Date().toISOString() }],
        }),
      ),
      http.get('*/api/v1/ai/conversations/conv-3', () =>
        HttpResponse.json({
          data: { id: 'conv-3', messages: [{ id: 'm1', role: 'user', content: 'vendas por país' }] },
        }),
      ),
    );

    renderWithProviders(<AssistantDock />);
    await userEvent.click(screen.getByRole('button', { name: 'Conversas recentes' }));
    await userEvent.click(await screen.findByText('Vendas por país'));

    expect(await screen.findByText('vendas por país')).toBeInTheDocument();
    await waitFor(() => expect(useChatStore.getState().conversationId).toBe('conv-3'));
  });

  it('forgets the stored pointer on "nova conversa"', async () => {
    keyHandler(WITH_KEY);
    window.sessionStorage.setItem('md.assistant.conversation', 'conv-7');
    renderWithProviders(<AssistantDock />);

    await userEvent.click(screen.getByRole('button', { name: 'Nova conversa' }));
    expect(window.sessionStorage.getItem('md.assistant.conversation')).toBeNull();
  });
});

describe('AssistantDock — message affordances', () => {
  it('copies an assistant answer to the clipboard', async () => {
    keyHandler(WITH_KEY);
    const writeText = vi.fn(() => Promise.resolve());
    Object.assign(navigator, { clipboard: { writeText } });
    seedMessages([
      { id: 'a1', role: 'assistant', parts: [{ kind: 'text', id: 't', text: 'Resposta final.' }] },
    ]);
    renderWithProviders(<AssistantDock />);

    await userEvent.click(screen.getByRole('button', { name: 'Copiar resposta' }));
    expect(writeText).toHaveBeenCalledWith('Resposta final.');
    expect(await screen.findByRole('button', { name: 'Copiado' })).toBeInTheDocument();
  });

  it('expands a tool chip into its raw input and output', async () => {
    keyHandler(WITH_KEY);
    seedMessages([
      {
        id: 'a1',
        role: 'assistant',
        parts: [
          {
            kind: 'tool',
            id: 'c1',
            toolName: 'probe_dataset_sql',
            status: 'done',
            input: { sql: 'select 1' },
            output: '{"columns":["a"]}',
          },
        ],
      },
    ]);
    renderWithProviders(<AssistantDock />);

    expect(screen.getByText('SQL validado')).toBeInTheDocument();
    expect(screen.queryByText(/select 1/)).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'Ver detalhes' }));
    expect(screen.getByText(/select 1/)).toBeInTheDocument();
    expect(screen.getByText(/columns/)).toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'Ocultar detalhes' }));
    expect(screen.queryByText(/select 1/)).not.toBeInTheDocument();
  });

  it('leaves a payload-free chip as a plain non-interactive label', () => {
    keyHandler(WITH_KEY);
    seedMessages([
      {
        id: 'a1',
        role: 'assistant',
        parts: [{ kind: 'tool', id: 'c1', toolName: 'list_widgets', status: 'running' }],
      },
    ]);
    renderWithProviders(<AssistantDock />);

    expect(screen.getByText('Listando análises…')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Ver detalhes' })).not.toBeInTheDocument();
  });
});

describe('AssistantDock — composer prefill', () => {
  it('picks up a prefill queued before the dock was open', async () => {
    keyHandler(WITH_KEY);
    // Order of a cell click: the dock is still unmounted when the text lands.
    useChatStore.getState().prefill('Sobre a análise "Vendas": ');
    renderWithProviders(<AssistantDock />);

    const composer = await screen.findByLabelText('Mensagem para o assistente');
    expect(composer).toHaveValue('Sobre a análise "Vendas": ');
    // Drained, so re-opening the dock later does not resurrect it.
    expect(useChatStore.getState().prefillText).toBeNull();
    expect(composer).toHaveFocus();
  });

  it('picks up a prefill queued while the dock is already open', async () => {
    keyHandler(WITH_KEY);
    renderWithProviders(<AssistantDock />);
    const composer = await screen.findByLabelText('Mensagem para o assistente');

    await waitFor(() => expect(composer).not.toBeDisabled());
    useChatStore.getState().prefill('Sobre a análise "Receita": ');

    await waitFor(() => expect(composer).toHaveValue('Sobre a análise "Receita": '));
    expect(useChatStore.getState().prefillText).toBeNull();
  });
});

describe('AssistantDock — who pays and who reads', () => {
  it('tells that administrators read it before anything can be written', async () => {
    let tell = () => {};
    const told = new Promise<void>((resolve) => (tell = resolve));
    keyHandler(WITH_KEY);
    server.use(
      http.get('*/api/v1/ai/assistant', async () => {
        await told;
        return HttpResponse.json({ data: { ...INFO, readable: true } });
      }),
    );
    const send = vi.fn(() => Promise.resolve());
    useChatStore.setState({ send });
    renderWithProviders(<AssistantDock />);
    const composer = await screen.findByLabelText('Mensagem para o assistente');
    await screen.findByText('Como posso ajudar?');
    await userEvent.type(composer, 'oi{Enter}');
    expect(send).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: 'Quais conectores temos?' })).toBeDisabled();
    tell();
    expect(
      await screen.findByText('Administradores da organização podem ler esta conversa.'),
    ).toBeInTheDocument();
    await userEvent.type(composer, '{Enter}');
    expect(send).toHaveBeenCalledWith('oi');
  });

  it('works with the account of the organization, and shows what is left', async () => {
    keyHandler(WITHOUT_KEY, {
      name: 'Nina',
      sharedKey: true,
      quota: { whose: 'person', used: 8, limit: 10, remaining: 2 },
    });
    renderWithProviders(<AssistantDock />);
    expect(await screen.findByText('Nina')).toBeInTheDocument();
    expect(screen.getByTestId('assistant-notice')).toHaveTextContent('Restam 2 de 10 perguntas');
    await waitFor(() =>
      expect(screen.getByLabelText('Mensagem para o assistente')).not.toBeDisabled(),
    );
  });

  it('does not offer to try again what a limit refused', async () => {
    keyHandler(WITH_KEY);
    useChatStore.setState({
      error: { code: 'ai.limit_reached', message: 'x' },
      lastUserMessage: 'oi',
    });
    renderWithProviders(<AssistantDock />);
    expect(await screen.findByText(/As perguntas da organização acabaram/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Tentar novamente' })).not.toBeInTheDocument();
  });

  it('stores what the person thinks of an answer, and why', async () => {
    keyHandler(WITH_KEY);
    const rated = vi.fn();
    server.use(
      http.put('*/api/v1/ai/conversations/c1/messages/m1/rating', async ({ request }) => {
        rated(await request.json());
        return new HttpResponse(null, { status: 204 });
      }),
    );
    useChatStore.setState({ conversationId: 'c1' });
    seedMessages([
      {
        id: 'a1',
        role: 'assistant',
        answerId: 'm1',
        parts: [{ kind: 'text', id: 't', text: 'Foram 5.' }],
      },
    ]);
    renderWithProviders(<AssistantDock />);
    const bad = await screen.findByRole('button', { name: 'Resposta ruim' });
    await userEvent.click(bad);
    await waitFor(() => expect(rated).toHaveBeenCalledWith({ rating: 'down' }));
    expect(bad).toHaveAttribute('aria-pressed', 'true');
    await userEvent.type(screen.getByLabelText('O que estava errado? (opcional)'), 'Mês errado');
    await userEvent.keyboard('{Enter}');
    await waitFor(() =>
      expect(rated).toHaveBeenLastCalledWith({ rating: 'down', remark: 'Mês errado' }),
    );
    await userEvent.click(bad);
    await waitFor(() => expect(rated).toHaveBeenLastCalledWith({ rating: null }));
  });
});
