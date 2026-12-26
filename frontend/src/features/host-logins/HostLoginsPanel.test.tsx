import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/notifications/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import type { HostLogin } from './api';
import { HostLoginsPanel } from './HostLoginsPanel';

const portal: HostLogin = {
  ulid: '01jd0000000000000000host01',
  name: 'Portal',
  enabled: true,
  addsPeople: true,
  opensStudio: false,
  can: ['browse'],
  createdBy: 'Ana',
  lastUsedAt: null,
  lastRefusal: 'expired',
  lastRefusedAt: '2026-12-26T10:00:00+00:00',
};
const server = setupTestServer(
  http.get('*/api/v1/sso/host-logins', () => HttpResponse.json({ data: [portal] })),
);

beforeAll(async () => {
  await i18n.changeLanguage('en');
});

describe('HostLoginsPanel', () => {
  it('says what a system may do, and why somebody did not come in', async () => {
    renderWithProviders(<HostLoginsPanel />);
    expect(await screen.findByText('Go through the folders')).toBeInTheDocument();
    expect(screen.queryByText('Opens the studio')).not.toBeInTheDocument();
    expect(screen.getByText(/Last refusal on .*: the note is over/)).toBeInTheDocument();
  });

  it('says what opening the studio gives away, and shows the secret once', async () => {
    let sent: unknown;
    server.use(
      http.post('*/api/v1/sso/host-logins', async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json(
          { data: { ...portal, ulid: '01jd0000000000000000host02', secret: 's3cret' } },
          { status: 201 },
        );
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<HostLoginsPanel />);
    await user.click(await screen.findByRole('button', { name: 'Connect a system' }));
    const editor = within(await screen.findByRole('dialog'));
    await user.type(editor.getByLabelText('Name'), 'ERP');
    for (const box of editor.getAllByRole('checkbox')) expect(box).not.toBeChecked();
    expect(editor.queryByText(/also as an administrator/)).not.toBeInTheDocument();
    await user.click(editor.getByRole('checkbox', { name: 'Opens the studio' }));
    expect(editor.getByText(/also as an administrator/)).toHaveTextContent(/never in the page/);
    await user.click(editor.getByRole('checkbox', { name: 'Get notices' }));
    await user.click(editor.getByRole('button', { name: 'Connect' }));

    expect(await screen.findByLabelText('Secret')).toHaveValue('s3cret');
    expect(sent).toEqual({
      name: 'ERP',
      enabled: true,
      addsPeople: false,
      opensStudio: true,
      can: ['notices'],
    });
    await user.click(screen.getByRole('button', { name: 'I kept it' }));
    await waitFor(() => expect(screen.queryByDisplayValue('s3cret')).not.toBeInTheDocument());
  });
});
