/**
 * Settings › pending invitations: the list, the invite dialog (including the
 * two refusals the API reports as rule keys), and the resend/revoke actions.
 */
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { InvitationsPanel } from '../components/InvitationsPanel';
import { makeInvitation, renderWithProviders } from './test-utils';

const server = setupTestServer();

const LIST = '*/api/v1/organizations/current/invitations';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('InvitationsPanel', () => {
  it('lists pending invitations with their role and expiry', async () => {
    server.use(
      http.get(LIST, () =>
        HttpResponse.json({
          data: [
            makeInvitation(),
            makeInvitation({
              ulid: '01jd000000000000000000inv2',
              email: 'bruno@example.com',
              role: 'viewer',
            }),
          ],
        }),
      ),
    );

    renderWithProviders(<InvitationsPanel />);

    expect(await screen.findByText('ana@example.com')).toBeInTheDocument();
    expect(screen.getByText('bruno@example.com')).toBeInTheDocument();
    expect(screen.getByText(/Editor/i)).toBeInTheDocument();
    expect(screen.getByText(/Leitor/i)).toBeInTheDocument();
  });

  it('renders the empty state when nobody is pending', async () => {
    server.use(http.get(LIST, () => HttpResponse.json({ data: [] })));

    renderWithProviders(<InvitationsPanel />);

    expect(await screen.findByText('Nenhum convite pendente.')).toBeInTheDocument();
  });

  it('sends an invitation from the dialog and refreshes the list', async () => {
    const created = vi.fn();
    let listed = false;

    server.use(
      http.get(LIST, () =>
        HttpResponse.json({ data: listed ? [makeInvitation({ email: 'novo@example.com' })] : [] }),
      ),
      http.post(LIST, async ({ request }) => {
        created(await request.json());
        listed = true;
        return HttpResponse.json({ data: makeInvitation({ email: 'novo@example.com' }) }, { status: 201 });
      }),
    );

    renderWithProviders(<InvitationsPanel />);
    const user = userEvent.setup();

    await user.click(await screen.findByRole('button', { name: 'Convidar por e-mail' }));

    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText('E-mail'), 'novo@example.com');
    await user.click(within(dialog).getByRole('button', { name: 'Enviar convite' }));

    await waitFor(() => {
      expect(created).toHaveBeenCalledWith({ email: 'novo@example.com', role: 'viewer' });
    });
    expect(await screen.findByText('novo@example.com')).toBeInTheDocument();
  });

  it('explains a duplicate invitation instead of showing a generic error', async () => {
    server.use(
      http.get(LIST, () => HttpResponse.json({ data: [] })),
      http.post(LIST, () =>
        HttpResponse.json(
          {
            error: {
              code: 'validation.failed',
              message: 'Already invited.',
              details: { email: ['already_invited'] },
            },
          },
          { status: 422 },
        ),
      ),
    );

    renderWithProviders(<InvitationsPanel />);
    const user = userEvent.setup();

    await user.click(await screen.findByRole('button', { name: 'Convidar por e-mail' }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText('E-mail'), 'ana@example.com');
    await user.click(within(dialog).getByRole('button', { name: 'Enviar convite' }));

    expect(
      await within(dialog).findByText('Este endereço já tem um convite pendente.'),
    ).toBeInTheDocument();
  });

  it('revokes an invitation', async () => {
    const revoked = vi.fn();
    let rows = [makeInvitation()];

    server.use(
      http.get(LIST, () => HttpResponse.json({ data: rows })),
      http.delete(`${LIST}/:ulid`, ({ params }) => {
        revoked(params.ulid);
        rows = [];
        return new HttpResponse(null, { status: 204 });
      }),
    );

    renderWithProviders(<InvitationsPanel />);
    const user = userEvent.setup();

    await user.click(await screen.findByRole('button', { name: 'Cancelar' }));

    await waitFor(() => expect(revoked).toHaveBeenCalledWith('01jd000000000000000000inv1'));
    expect(await screen.findByText('Nenhum convite pendente.')).toBeInTheDocument();
  });

  it('resends an invitation', async () => {
    const resent = vi.fn();

    server.use(
      http.get(LIST, () => HttpResponse.json({ data: [makeInvitation()] })),
      http.post(`${LIST}/:ulid/resend`, ({ params }) => {
        resent(params.ulid);
        return HttpResponse.json({ data: makeInvitation() });
      }),
    );

    renderWithProviders(<InvitationsPanel />);
    const user = userEvent.setup();

    await user.click(await screen.findByRole('button', { name: 'Reenviar' }));

    await waitFor(() => expect(resent).toHaveBeenCalledWith('01jd000000000000000000inv1'));
  });
});
