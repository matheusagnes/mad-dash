import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { DASH_ULID, WIDGET_ULID, renderWithProviders } from '../__tests__/test-utils';
import type { Notices } from '../types';
import { NoticesDialog } from './NoticesDialog';

const none: Notices = {
  email: 'pia@one.example',
  subscription: null,
  alerts: [],
  formats: ['pdf'],
};
const at = `*/api/v1/dashboards/${DASH_ULID}/notices`;
const server = setupTestServer(http.get(at, () => HttpResponse.json({ data: none })));

beforeAll(async () => {
  await i18n.changeLanguage('en');
});

const shown = (card?: string) =>
  renderWithProviders(
    <NoticesDialog
      dashboard={DASH_ULID}
      cards={[{ ulid: WIDGET_ULID, name: 'Sales by day' }]}
      filters={{ region: 'south' }}
      onClose={vi.fn()}
      {...(card ? { card } : {})}
    />,
  );

describe('NoticesDialog', () => {
  it('asks for the dashboard by email, to nobody else, with the filters on the screen', async () => {
    let sent: Record<string, unknown> = {};
    server.use(
      http.put(`${at}/subscription`, async ({ request }) => {
        sent = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: sent });
      }),
    );
    const user = userEvent.setup();
    shown();
    expect(await screen.findByText(/goes to pia@one.example/)).toBeInTheDocument();
    expect(screen.getByRole('checkbox', { name: /pdf/i })).not.toBeChecked();
    expect(screen.queryByRole('checkbox', { name: /excel|xlsx/i })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Use the filters on the screen' }));
    expect(screen.getByText('With 1 filter chosen')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Start getting it' }));
    await waitFor(() =>
      expect(sent).toMatchObject({ filters: { region: 'south' }, enabled: true }),
    );
    expect(sent).not.toHaveProperty('recipients');
  });

  it('follows a number of the card that it was opened from', async () => {
    let sent: unknown;
    server.use(
      http.get(`${at}/cards/${WIDGET_ULID}`, () =>
        HttpResponse.json({ data: { metrics: ['revenue'], dateMetrics: [] } }),
      ),
      http.post(`${at}/alerts`, async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json({ data: {} }, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    shown(WIDGET_ULID);
    const numbers = within(await screen.findByRole('region', { name: 'Tell me about a number' }));
    await waitFor(() => expect(numbers.getByLabelText('Value')).toBeInTheDocument());
    await user.type(numbers.getByLabelText('Value'), '500');
    await waitFor(() =>
      expect(numbers.getByRole('button', { name: 'Create notice' })).toBeEnabled(),
    );
    await user.click(numbers.getByRole('button', { name: 'Create notice' }));
    await waitFor(() =>
      expect(sent).toEqual({
        widget: WIDGET_ULID,
        metricPath: 'revenue',
        operator: 'gt',
        threshold: 500,
        aggregation: 'first',
        cooldownMinutes: 1440,
      }),
    );
  });
});
