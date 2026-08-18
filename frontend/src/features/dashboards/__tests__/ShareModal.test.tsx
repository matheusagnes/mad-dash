/**
 * "Compartilhar" — the last step of the flow a new user walks, and the one
 * that used to end in a white screen.
 *
 * The studio invented its own names for this endpoint (`mode`,
 * `allowedOrigins`) while the API has always spoken `orgShare` /
 * `embedOrigins`. Reading therefore handed the form `undefined` (one
 * `.map()` away from replacing the whole page with React Router's error
 * boundary) and writing sent a payload the server validated away, so sharing
 * silently never took effect. These tests pin BOTH halves of the contract.
 */
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { ShareModal } from '../components/ShareModal';
import { DASH_ULID } from './fixtures';
import { renderWithProviders } from './test-utils';

/** Exactly what DashboardShareController::payload() answers. */
const SERVER_PAYLOAD = {
  orgShare: false,
  embedOrigins: ['https://app.example.com'],
  shares: [],
};

let payload: unknown = SERVER_PAYLOAD;
let status = 200;
const puts = vi.fn();

setupTestServer(
  http.get(`*/api/v1/dashboards/${DASH_ULID}/share`, () =>
    status === 200
      ? HttpResponse.json({ data: payload })
      : HttpResponse.json(
          { error: { code: 'resource.not_found', message: 'Not found.' } },
          { status },
        ),
  ),
  http.put(`*/api/v1/dashboards/${DASH_ULID}/share`, async ({ request }) => {
    puts(await request.json());
    return HttpResponse.json({ data: SERVER_PAYLOAD });
  }),
  http.get(`*/api/v1/dashboards/${DASH_ULID}/public-link`, () =>
    HttpResponse.json({ data: null }),
  ),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  payload = SERVER_PAYLOAD;
  status = 200;
  puts.mockClear();
});

function open() {
  return renderWithProviders(
    <ShareModal open onOpenChange={() => {}} dashboardUlid={DASH_ULID} published />,
  );
}

describe('ShareModal', () => {
  it('reads the server payload instead of crashing on names it invented', async () => {
    open();

    expect(await screen.findByText('https://app.example.com')).toBeInTheDocument();
    expect(screen.getByRole('radio', { name: /Somente eu/ })).toHaveAttribute(
      'aria-checked',
      'true',
    );
  });

  it('reflects org-wide sharing when the server reports it', async () => {
    payload = { ...SERVER_PAYLOAD, orgShare: true };
    open();

    await waitFor(() =>
      expect(screen.getByRole('radio', { name: /Toda a organiza/i })).toHaveAttribute(
        'aria-checked',
        'true',
      ),
    );
  });

  it('survives a payload with neither field rather than blanking the page', async () => {
    payload = {};
    open();

    // The form still mounts; it simply has nothing to show yet.
    expect(await screen.findByRole('button', { name: 'Salvar' })).toBeInTheDocument();
  });

  it('writes the payload the API actually validates', async () => {
    const user = userEvent.setup();
    open();

    await user.click(await screen.findByRole('radio', { name: /Toda a organiza/i }));
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(puts).toHaveBeenCalledTimes(1));
    expect(puts.mock.calls[0][0]).toEqual({
      orgShare: true,
      embedOrigins: ['https://app.example.com'],
    });
  });

  it('keeps an added origin in the write', async () => {
    const user = userEvent.setup();
    open();

    await user.type(
      await screen.findByLabelText('Nova origem'),
      'https://intranet.example.com',
    );
    await user.click(screen.getByRole('button', { name: /Adicionar/ }));
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(puts).toHaveBeenCalledTimes(1));
    expect(puts.mock.calls[0][0]).toMatchObject({
      embedOrigins: ['https://app.example.com', 'https://intranet.example.com'],
    });
  });

  it('offers a retry instead of an empty form when the read fails', async () => {
    status = 404;
    open();

    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /tentar|repetir/i })).toBeInTheDocument();
    // Crucially: no Save button over settings nobody could read.
    expect(screen.queryByRole('button', { name: 'Salvar' })).not.toBeInTheDocument();
  });
});
