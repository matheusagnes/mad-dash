// The chart-side flow. A dashboard mounts ONE of these per cell, so the thing
// worth pinning is what it costs when nobody is using it: nothing.

import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import type { ReactElement } from 'react';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { MarkEventLauncher } from '../components/MarkEventLauncher';
import type { Timeline } from '../types';

class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;

const TIMELINE: Timeline = {
  ulid: '01jd00000000000000000tl01',
  name: 'Releases',
  description: null,
  icon: 'rocket',
  color: 'var(--c-2)',
  archived: false,
  scope: 'org',
  dashboard: null,
  dataset: null,
  eventsCount: 0,
  createdAt: null,
  updatedAt: null,
};

function renderLauncher(ui: ReactElement) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(<QueryClientProvider client={queryClient}>{ui}</QueryClientProvider>);
}

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('MarkEventLauncher', () => {
  it('costs nothing while closed — no request, no DOM', async () => {
    const listed = vi.fn();
    server.use(
      http.get('*/api/v1/timelines', () => {
        listed();
        return HttpResponse.json({ data: [TIMELINE] });
      }),
    );

    const { container } = renderLauncher(<MarkEventLauncher at={null} onClose={() => {}} />);

    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(container).toBeEmptyDOMElement();
    expect(listed).not.toHaveBeenCalled();
  });

  it('opens with the clicked bucket already filled in and posts to the timeline', async () => {
    const user = userEvent.setup();
    let posted: Record<string, unknown> | null = null;
    let postedTo = '';

    server.use(
      http.get('*/api/v1/timelines', () => HttpResponse.json({ data: [TIMELINE] })),
      http.post('*/api/v1/timelines/:ulid/events', async ({ request, params }) => {
        postedTo = String(params.ulid);
        posted = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: {} }, { status: 201 });
      }),
    );

    renderLauncher(<MarkEventLauncher at="2026-08-14" onClose={() => {}} />);

    // The date the user clicked is already there — that is the whole feature.
    const date = await screen.findByLabelText('Quando');
    expect(date).toHaveValue('2026-08-14');

    await user.type(screen.getByLabelText('O que aconteceu'), 'v4.2 no ar');
    await user.click(screen.getByRole('button', { name: 'Marcar evento' }));

    await waitFor(() => expect(posted).not.toBeNull());
    expect(postedTo).toBe(TIMELINE.ulid);
    expect(posted).toMatchObject({ title: 'v4.2 no ar', at: '2026-08-14' });
  });

  it('sends which number of the card goes with the event, and never its value', async () => {
    const user = userEvent.setup();
    const posted: Record<string, unknown>[] = [];
    server.use(
      http.get('*/api/v1/timelines', () => HttpResponse.json({ data: [TIMELINE] })),
      http.post('*/api/v1/timelines/:ulid/events', async ({ request }) => {
        posted.push((await request.json()) as Record<string, unknown>);
        return posted.length === 1
          ? HttpResponse.json(
              { error: { code: 'auth.forbidden', message: 'No', details: null } },
              { status: 403 },
            )
          : HttpResponse.json({ data: {} }, { status: 201 });
      }),
    );
    const onClose = vi.fn();
    renderLauncher(
      <MarkEventLauncher
        at="2026-08-14"
        card={{
          numbers: [
            { label: 'Receita', value: 10 },
            { label: 'Pedidos', value: 3 },
          ],
          point: '2026-08-14',
          asked: { widget: 'w1', dashboard: 'd1', params: {}, filters: { region: 'sul' } },
        }}
        onClose={onClose}
      />,
    );

    const number = await screen.findByLabelText('Número que vai junto');
    expect(number).toHaveDisplayValue('Receita: 10');
    await user.selectOptions(number, 'Pedidos: 3');
    await user.type(screen.getByLabelText('O que aconteceu'), 'Queda');
    await user.click(screen.getByRole('button', { name: 'Marcar evento' }));

    // A refusal is said, and what was typed stays.
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
    expect(posted[0]).toMatchObject({
      title: 'Queda',
      widget: 'w1',
      dashboard: 'd1',
      metric: 'Pedidos',
      point: '2026-08-14',
      filters: { region: 'sul' },
    });
    expect(JSON.stringify(posted[0])).not.toContain('"value"');

    await user.selectOptions(number, 'Nenhum');
    await user.click(screen.getByRole('button', { name: 'Marcar evento' }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(posted[1]).not.toHaveProperty('widget');
    expect(posted[1]).not.toHaveProperty('metric');
  });

  it('offers to create the first timeline instead of a dead form', async () => {
    server.use(http.get('*/api/v1/timelines', () => HttpResponse.json({ data: [] })));

    renderLauncher(<MarkEventLauncher at="2026-08-14" onClose={() => {}} />);

    expect(
      await screen.findByText(
        'Você ainda não tem nenhuma linha do tempo para guardar este evento.',
      ),
    ).toBeInTheDocument();
  });
});
