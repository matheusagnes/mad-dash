import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import type { AssistantSettings } from '../api';
import { AssistantPanel } from '../components/AssistantPanel';
import { accountsOf, openRouter, renderWithProviders } from './test-utils';

const server = setupTestServer();
const SETTINGS: AssistantSettings = {
  name: 'Nina',
  icon: null,
  face: { name: 'Nina' },
  instructions: '',
  visitorInstructions: '',
  sharesKey: false,
  onlyVerified: false,
  readable: false,
  readableSince: null,
  limits: { studio: 100 },
};
const meta = {
  maxInstructions: 4000,
  maxVisitorInstructions: 2000,
  installationMonthly: 1000,
  visitorsMayAsk: true,
};
const ana = { ulid: 'A', name: 'Ana', email: 'ana@example.com' };
const sent = vi.fn();

beforeAll(async () => {
  await i18n.changeLanguage('en');
});

beforeEach(() => {
  sent.mockClear();
  server.use(
    http.get('*/api/v1/ai/org-keys', () =>
      HttpResponse.json({ data: accountsOf({ openrouter: openRouter }) }),
    ),
    http.get('*/api/v1/organizations/members', () => HttpResponse.json({ data: [ana] })),
    http.get('*/api/v1/ai/settings', () => HttpResponse.json({ data: SETTINGS, meta })),
    http.put('*/api/v1/ai/settings', async ({ request }) => {
      const patch = (await request.json()) as Partial<AssistantSettings>;
      sent(patch);
      return HttpResponse.json({
        data: {
          ...SETTINGS,
          ...patch,
          readableSince: patch.readable ? '2026-12-26T10:00:00+00:00' : null,
        },
        meta,
      });
    }),
    http.get('*/api/v1/ai/usage', () =>
      HttpResponse.json({
        data: {
          period: '2026-12',
          origins: [
            { origin: 'studio_assistant', questions: 40, inputTokens: 9000, outputTokens: 1000 },
            { origin: 'studio_own_account', questions: 7, inputTokens: 1, outputTokens: 1 },
          ],
          people: [
            { ...ana, questions: 47, inputTokens: 9001, outputTokens: 1001, good: 3, bad: 2 },
          ],
        },
      }),
    ),
    http.get('*/api/v1/ai/reviews', () =>
      HttpResponse.json({
        data: [
          { id: 'c1', title: 'Sales', updatedAt: '2026-12-26T11:00:00+00:00', person: ana },
        ],
        meta: { page: 1, perPage: 25, total: 1 },
      }),
    ),
    http.get('*/api/v1/ai/reviews/c1', () =>
      HttpResponse.json({
        data: {
          id: 'c1',
          title: 'Sales',
          updatedAt: '2026-12-26T11:00:00+00:00',
          person: ana,
          messages: [
            message('m1', 'user', 'How much?'),
            {
              ...message('m2', 'assistant', '<img src=x onerror=alert(1)>'),
              tools: ['list_dashboards'],
              rating: 'down',
              remark: 'Wrong month.',
            },
          ],
        },
      }),
    ),
  );
});

const message = (id: string, role: string, content: string) => ({
  id,
  role,
  content,
  tools: [],
  rating: null,
  remark: null,
  createdAt: null,
});

it('saves the limits, and empty is no limit', async () => {
  renderWithProviders(<AssistantPanel />);
  const studio = await screen.findByLabelText('Studio, everybody together');
  expect(studio).toHaveValue(100);
  await userEvent.clear(studio);
  await userEvent.type(screen.getByLabelText('Public links'), '0');
  const form = studio.closest('form') as HTMLFormElement;
  await userEvent.click(within(form).getByRole('button', { name: 'Save' }));
  await waitFor(() =>
    expect(sent).toHaveBeenCalledWith({
      limits: { person: null, studio: null, embed: null, link: 0, digest: null },
    }),
  );
});

it('shows what was used against the limit, and by whom', async () => {
  renderWithProviders(<AssistantPanel />);
  expect(await screen.findByText('40 of 100')).toBeInTheDocument();
  expect(screen.getByText('Studio, accounts of the people')).toBeInTheDocument();
  const row = screen.getByText('Ana').closest('tr') as HTMLTableRowElement;
  expect(within(row).getByText('47')).toBeInTheDocument();
  expect(within(row).getByText('10,002')).toBeInTheDocument();
});

it('opens the conversations only after the administrator decides, and shows them as text', async () => {
  const { container } = renderWithProviders(<AssistantPanel />);
  const choice = await screen.findByRole('switch', {
    name: 'Administrators may read the conversations',
  });
  expect(screen.queryByText('Sales')).not.toBeInTheDocument();
  await userEvent.click(choice);
  await userEvent.click(await screen.findByRole('button', { name: /Sales/ }));
  const conversation = await screen.findByRole('dialog');
  expect(await within(conversation).findByText('<img src=x onerror=alert(1)>')).toBeInTheDocument();
  expect(within(conversation).getByText('Bad answers: Wrong month.')).toBeInTheDocument();
  expect(within(conversation).getByText('Tools used: list_dashboards')).toBeInTheDocument();
  expect(container.ownerDocument.querySelector('img[src="x"]')).toBeNull();
});
