import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import {
  CHANNEL_ULID,
  DASH_ULID,
  channelsHandler,
  groupsHandler,
  dashboardHandler,
  makeChannel,
  makeSubscription,
  renderWithProviders,
} from '../__tests__/test-utils';
import { Toaster } from '@/shared/ui/sonner';
import type { SubscriptionPayload } from '../types';
import { SubscriptionsModal } from './SubscriptionsModal';

// The form mounts a ChannelPicker, so the org-wide channel list is requested
// by every case here; suites that care override it with server.use().
const server = setupTestServer(channelsHandler(), groupsHandler(), dashboardHandler());

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('SubscriptionsModal', () => {
  it('lets a legacy subscription be reviewed and saved before delivery resumes', async () => {
    let saved = false;
    server.use(
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () =>
        HttpResponse.json({ data: [makeSubscription({ needsAccessReview: !saved })] }),
      ),
      http.patch(
        '*/api/v1/dashboards/:dashboard/subscriptions/:subscription',
        async ({ request }) => {
          const body = (await request.json()) as Record<string, unknown>;
          expect(body).not.toHaveProperty('run_as_user_id');
          saved = true;
          return HttpResponse.json({ data: makeSubscription({ needsAccessReview: false }) });
        },
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );
    expect(await screen.findByText(/Envios aguardando revisão de acesso/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Editar assinatura/ }));
    await user.click(screen.getByRole('button', { name: 'Salvar' }));
    await waitFor(() => expect(saved).toBe(true));
    await waitFor(() =>
      expect(screen.queryByText(/Envios aguardando revisão de acesso/)).not.toBeInTheDocument(),
    );
  });

  it('says in the language of the person why it will not send', async () => {
    server.use(
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () =>
        HttpResponse.json({ data: [makeSubscription()] }),
      ),
      http.patch('*/api/v1/dashboards/:dashboard/subscriptions/:subscription', () =>
        HttpResponse.json(
          { error: { code: 'lake.other_customer', message: 'It has something of another.' } },
          { status: 422 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(
      <>
        <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />
        <Toaster />
      </>,
    );
    await user.click(await screen.findByRole('button', { name: /Editar assinatura/ }));
    await user.click(screen.getByRole('button', { name: 'Salvar' }));
    expect(
      await screen.findByText(/Eles só podem sair em painéis desse cliente/),
    ).toBeInTheDocument();
  });

  it('lists existing subscriptions with their cadence and next run', async () => {
    server.use(
      http.get('*/api/v1/dashboards/:ulid/subscriptions', ({ params }) => {
        expect(params.ulid).toBe(DASH_ULID);
        return HttpResponse.json({
          data: [
            makeSubscription({ scheduleKind: 'weekly', weekday: 1, hour: 9 }),
            makeSubscription({ ulid: 'sub-2', scheduleKind: 'monthly', monthday: 5, hour: 7 }),
          ],
        });
      }),
    );

    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );

    expect(await screen.findByText('Toda segunda-feira às 09:00')).toBeInTheDocument();
    expect(screen.getByText('Dia 5 de cada mês às 07:00')).toBeInTheDocument();
  });

  it('creates a weekly subscription and sends the cadence parts', async () => {
    let created: SubscriptionPayload | null = null;
    let listCalls = 0;

    server.use(
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () => {
        listCalls += 1;
        return HttpResponse.json({ data: [] });
      }),
      http.post('*/api/v1/dashboards/:ulid/subscriptions', async ({ request }) => {
        created = (await request.json()) as SubscriptionPayload;
        return HttpResponse.json({ data: makeSubscription() }, { status: 201 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );

    await user.click(await screen.findByRole('button', { name: 'Nova assinatura' }));

    await user.type(screen.getByLabelText('Destinatários'), 'ana@example.com{Enter}');
    await user.selectOptions(screen.getByLabelText('Frequência'), 'weekly');
    await user.selectOptions(screen.getByLabelText('Dia da semana'), '3');
    await user.selectOptions(screen.getByLabelText('Horário'), '7');

    const timezone = screen.getByLabelText('Fuso horário');
    await user.clear(timezone);
    await user.type(timezone, 'America/Sao_Paulo');

    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() =>
      expect(created).toEqual({
        // Today's behaviour, sent explicitly so switching back off an AI
        // summary is a normal write rather than a special case.
        mode: 'digest',
        insight: { drill: true },
        recipients: ['ana@example.com'],
        channels: [],
        attachments: [],
        filters: {},
        charts: true,
        onlyWithRows: false,
        subject: null,
        replyTo: null,
        groups: [],
        summary: null,
        scheduleKind: 'weekly',
        hour: 7,
        weekday: 3,
        // Not this cadence's business — the server nulls it either way.
        monthday: null,
        timezone: 'America/Sao_Paulo',
        enabled: true,
      }),
    );

    // The list is invalidated on success (initial load + refetch).
    await waitFor(() => expect(listCalls).toBeGreaterThan(1));
  });

  it('switches to the AI summary, reveals the drill option and submits mode=insight', async () => {
    let created: SubscriptionPayload | null = null;

    server.use(
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () => HttpResponse.json({ data: [] })),
      http.post('*/api/v1/dashboards/:ulid/subscriptions', async ({ request }) => {
        created = (await request.json()) as SubscriptionPayload;
        return HttpResponse.json({ data: makeSubscription({ mode: 'insight' }) }, { status: 201 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );

    await user.click(await screen.findByRole('button', { name: 'Nova assinatura' }));

    // The drill knob only means something for the AI summary.
    expect(screen.queryByRole('checkbox', { name: /Investigar a causa/ })).not.toBeInTheDocument();

    await user.selectOptions(screen.getByLabelText('O que enviar'), 'insight');

    const drill = screen.getByRole('checkbox', { name: /Investigar a causa/ });
    expect(drill).toBeChecked();
    // Detection never depends on the model, and a digest survives without a key.
    expect(
      screen.getByText(
        'A detecção de anomalias é determinística e roda sempre — a IA só escreve o texto.',
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByText('Sem chave de IA, o digest continua sendo enviado normalmente.'),
    ).toBeInTheDocument();

    await user.click(drill);
    await user.type(screen.getByLabelText('Destinatários'), 'ana@example.com{Enter}');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() =>
      expect(created).toMatchObject({ mode: 'insight', insight: { drill: false } }),
    );
  });

  it('rejects a malformed address before it reaches the request', async () => {
    const posts: unknown[] = [];
    server.use(
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () => HttpResponse.json({ data: [] })),
      http.post('*/api/v1/dashboards/:ulid/subscriptions', async ({ request }) => {
        posts.push(await request.json());
        return HttpResponse.json({ data: makeSubscription() }, { status: 201 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );

    await user.click(await screen.findByRole('button', { name: 'Nova assinatura' }));
    await user.type(screen.getByLabelText('Destinatários'), 'not-an-email{Enter}');

    expect(await screen.findByRole('alert')).toHaveTextContent('não é um endereço válido');

    await user.click(screen.getByRole('button', { name: 'Salvar' }));
    await waitFor(() => expect(posts).toHaveLength(0));
  });

  it('toggles an existing subscription without touching its cadence', async () => {
    let patched: { enabled?: boolean } | null = null;

    server.use(
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () =>
        HttpResponse.json({ data: [makeSubscription()] }),
      ),
      http.patch('*/api/v1/dashboards/:ulid/subscriptions/:sub', async ({ request }) => {
        patched = (await request.json()) as { enabled?: boolean };
        return HttpResponse.json({ data: makeSubscription({ enabled: false }) });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );

    await user.click(await screen.findByRole('switch', { name: /Ativar assinatura/ }));

    await waitFor(() => expect(patched).toEqual({ enabled: false }));
  });

  it('deletes a subscription', async () => {
    let deleted = false;
    server.use(
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () =>
        HttpResponse.json({ data: [makeSubscription()] }),
      ),
      http.delete('*/api/v1/dashboards/:ulid/subscriptions/:sub', () => {
        deleted = true;
        return new HttpResponse(null, { status: 204 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );

    await user.click(await screen.findByRole('button', { name: /Excluir assinatura/ }));
    await waitFor(() => expect(deleted).toBe(true));
  });

  it('sends the picked channels and attachment formats', async () => {
    let created: SubscriptionPayload | null = null;

    server.use(
      channelsHandler([makeChannel({ name: '#vendas' })]),
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () => HttpResponse.json({ data: [] })),
      http.post('*/api/v1/dashboards/:ulid/subscriptions', async ({ request }) => {
        created = (await request.json()) as SubscriptionPayload;
        return HttpResponse.json({ data: makeSubscription() }, { status: 201 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );

    await user.click(await screen.findByRole('button', { name: 'Nova assinatura' }));
    await user.type(screen.getByLabelText('Destinatários'), 'ana@example.com{Enter}');

    await user.click(await screen.findByRole('checkbox', { name: /#vendas/ }));
    await user.click(screen.getByRole('checkbox', { name: /XLSX/ }));

    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() =>
      expect(created).toMatchObject({
        recipients: ['ana@example.com'],
        channels: [CHANNEL_ULID],
        attachments: ['xlsx'],
      }),
    );
  });

  it('saves a subscription that only targets a channel', async () => {
    let created: SubscriptionPayload | null = null;

    server.use(
      channelsHandler([makeChannel({ name: '#vendas' })]),
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () => HttpResponse.json({ data: [] })),
      http.post('*/api/v1/dashboards/:ulid/subscriptions', async ({ request }) => {
        created = (await request.json()) as SubscriptionPayload;
        return HttpResponse.json({ data: makeSubscription({ recipients: [] }) }, { status: 201 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );

    await user.click(await screen.findByRole('button', { name: 'Nova assinatura' }));
    await user.click(await screen.findByRole('checkbox', { name: /#vendas/ }));
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    // No mailbox involved at all — the channel is the whole destination.
    await waitFor(() =>
      expect(created).toMatchObject({ recipients: [], channels: [CHANNEL_ULID] }),
    );
  });

  it('explains where to create channels when the organization has none', async () => {
    server.use(
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () => HttpResponse.json({ data: [] })),
    );

    const user = userEvent.setup();
    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );

    await user.click(await screen.findByRole('button', { name: 'Nova assinatura' }));

    expect(
      await screen.findByText(/Crie um em Configurações › Canais de entrega/),
    ).toBeInTheDocument();
    // …and the delivery split is stated where the choice is made.
    expect(
      screen.getByText(
        /E-mail, Telegram, Discord e o aplicativo do Slack recebem os gráficos e os anexos/,
      ),
    ).toBeInTheDocument();
  });

  it('saves an hourly subscription with its own filters, PDF, subject and reply address', async () => {
    let created: SubscriptionPayload | null = null;
    server.use(
      dashboardHandler([
        {
          key: 'region',
          label: 'Região',
          type: 'select',
          default: 'south',
          options: [
            { value: 'south', label: 'Sul' },
            { value: 'north', label: 'Norte' },
          ],
        },
        { key: 'seller', label: 'Vendedor', type: 'text' },
      ]),
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () => HttpResponse.json({ data: [] })),
      http.post('*/api/v1/dashboards/:ulid/subscriptions', async ({ request }) => {
        created = (await request.json()) as SubscriptionPayload;
        return HttpResponse.json({ data: makeSubscription() }, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );
    await user.click(await screen.findByRole('button', { name: 'Nova assinatura' }));
    await user.type(screen.getByLabelText('Destinatários'), 'ana@example.com{Enter}');
    await user.selectOptions(screen.getByLabelText('Frequência'), 'hourly');
    expect(screen.queryByLabelText('Horário')).not.toBeInTheDocument();

    await user.click(screen.getByRole('checkbox', { name: /^PDF/ }));
    await user.click(screen.getByRole('checkbox', { name: /Mostrar os gráficos/ }));
    await user.click(screen.getByRole('checkbox', { name: /Não enviar quando estiver vazio/ }));
    await user.click(await screen.findByRole('checkbox', { name: 'Região' }));
    await user.click(screen.getByRole('button', { name: 'Norte' }));
    // What is typed counts without a button to apply it.
    await user.click(screen.getByRole('checkbox', { name: 'Vendedor' }));
    await user.type(screen.getByRole('textbox', { name: 'Vendedor' }), 'Ana');
    await user.type(screen.getByLabelText('Assunto do e-mail'), ' Filial Norte ');
    await user.type(screen.getByLabelText('Responder para'), 'vendas@example.com');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() =>
      expect(created).toMatchObject({
        scheduleKind: 'hourly',
        attachments: ['pdf'],
        charts: false,
        onlyWithRows: true,
        filters: { region: 'north', seller: 'Ana' },
        subject: 'Filial Norte',
        replyTo: 'vendas@example.com',
      }),
    );
  });

  it('lets a filter that the dashboard lost be removed', async () => {
    let patched: Partial<SubscriptionPayload> | null = null;
    server.use(
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () =>
        HttpResponse.json({ data: [makeSubscription({ filters: { gone: 'x' } })] }),
      ),
      http.patch('*/api/v1/dashboards/:ulid/subscriptions/:sub', async ({ request }) => {
        patched = (await request.json()) as Partial<SubscriptionPayload>;
        return HttpResponse.json({ data: makeSubscription() });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );
    expect(await screen.findByText(/1 filtro próprio/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Editar assinatura/ }));
    expect(await screen.findByText(/não tem mais o filtro “gone”/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Tirar' }));
    await user.click(screen.getByRole('button', { name: 'Salvar' }));
    await waitFor(() => expect(patched).toMatchObject({ filters: {} }));
  });

  it('sends one now', async () => {
    let sent = '';
    server.use(
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () =>
        HttpResponse.json({ data: [makeSubscription({ scheduleKind: 'hourly' })] }),
      ),
      http.post('*/api/v1/dashboards/:ulid/subscriptions/:sub/send', ({ params }) => {
        sent = String(params.sub);
        return HttpResponse.json({ data: makeSubscription() }, { status: 202 });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );
    await user.click(
      await screen.findByRole('button', { name: 'Enviar agora a assinatura De hora em hora' }),
    );
    await waitFor(() => expect(sent).toBe(makeSubscription().ulid));
  });
});
