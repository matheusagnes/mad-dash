import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { VerifiedBadge } from '../components/VerifiedBadge';
import type { Verification } from '../types';

/**
 * The badge is only worth having if the STALE state reads differently from the
 * verified one — and says why. These tests pin exactly that, plus the fact that
 * the explanation is one tap away (a popover, not a hover tooltip, because a
 * phone has no hover).
 */
const VERIFIED: Verification = {
  state: 'verified',
  verifiedAt: '2026-03-12T10:00:00+00:00',
  verifiedBy: 'Ana',
  note: 'Conferido com o financeiro',
  staleSince: null,
  reason: null,
};

const STALE: Verification = {
  state: 'stale',
  verifiedAt: '2026-03-12T10:00:00+00:00',
  verifiedBy: 'Ana',
  note: null,
  staleSince: '2026-04-01T10:00:00+00:00',
  reason: 'dashboard_published',
};

setupTestServer(
  http.get('*/api/v1/governance/verifications/:type/:ulid', () =>
    HttpResponse.json({
      data: {
        verification: VERIFIED,
        events: [
          {
            action: 'verified',
            reason: null,
            note: null,
            actor: 'Ana',
            occurredAt: '2026-03-12T10:00:00+00:00',
          },
        ],
      },
    }),
  ),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

function renderBadge(ui: ReactElement) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });

  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('VerifiedBadge', () => {
  it('renders nothing when the object was never verified', () => {
    const { container } = renderBadge(
      <VerifiedBadge type="dashboard" ulid="d-1" verification={null} />,
    );

    expect(container).toBeEmptyDOMElement();
  });

  it('explains itself on tap, naming who verified it and when', async () => {
    const user = userEvent.setup();
    renderBadge(<VerifiedBadge type="dashboard" ulid="d-1" verification={VERIFIED} />);

    const badge = screen.getByRole('button', { name: 'Conteúdo verificado' });
    expect(badge).toHaveTextContent('Verificado');

    await user.click(badge);

    expect(await screen.findByText(/Verificado por Ana em 12\/03/)).toBeInTheDocument();
    expect(screen.getByText('Conferido com o financeiro')).toBeInTheDocument();
    expect(await screen.findByText(/Ana verificou em 12\/03/)).toBeInTheDocument();
  });

  it('says the content changed since the verification instead of disappearing', async () => {
    const user = userEvent.setup();
    renderBadge(<VerifiedBadge type="dashboard" ulid="d-1" verification={STALE} />);

    const badge = screen.getByRole('button', { name: 'Verificação desatualizada' });
    expect(badge).toHaveTextContent('Verificação vencida');

    await user.click(badge);

    expect(
      await screen.findByText(/Verificado em 12\/03, mas uma nova versão foi publicada/),
    ).toBeInTheDocument();
  });
});
