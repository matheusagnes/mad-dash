// The public-page assistant (jsdom). The panel duplicates the embed twin by
// design (the two entries never cross-import), so it gets its own suite rather
// than trusting the other one: the transport differs — the link token is the
// URL and no Authorization header is ever sent — and a divergence in the
// mirrored copy would otherwise ship unnoticed.
import { fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nextProvider } from 'react-i18next';
import { publicI18n } from '../../i18n';
import { usePublicStore } from '../../store';
import PublicAssistantPanel from '../PublicAssistantPanel';

const TOKEN = 'a'.repeat(64);
const SCOPE = 'The assistant reads only this dashboard, under the filters you applied.';

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as unknown as Response;
}

function stubFetch(...responses: Response[]) {
  const fetchMock = vi.fn(async () => responses.shift() ?? jsonResponse(500, {}));
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

/** The nth fetch call's arguments — the mock itself takes none, by design. */
function callArgs(mock: ReturnType<typeof stubFetch>, index: number) {
  return mock.mock.calls[index] as unknown as [string, RequestInit | undefined];
}

function failure(status: number, code: string, message: string, details?: unknown) {
  return jsonResponse(status, { error: { code, message, details } });
}

async function openPanel(user: ReturnType<typeof userEvent.setup>) {
  render(
    <I18nextProvider i18n={publicI18n}>
      <PublicAssistantPanel />
    </I18nextProvider>,
  );
  await user.click(screen.getByRole('button', { name: 'Open the dashboard assistant' }));
  return screen.getByRole('textbox');
}

async function ask(user: ReturnType<typeof userEvent.setup>, text: string) {
  const box = await openPanel(user);
  await user.type(box, text);
  await user.keyboard('{Enter}');
  return box;
}

beforeEach(async () => {
  await publicI18n.changeLanguage('en');
  usePublicStore.setState({ apiBase: '/api/public/v1', token: TOKEN });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('PublicAssistantPanel', () => {
  it('asks through the token-in-URL channel and renders the answer', async () => {
    const user = userEvent.setup();
    const fetchMock = stubFetch(
      jsonResponse(200, {
        data: { answer: 'Revenue grew 12% over the period.' },
        meta: { usage: { used: 1, limit: 50, remaining: 49 } },
      }),
    );

    await ask(user, 'How is revenue doing?');

    expect(await screen.findByText('Revenue grew 12% over the period.')).toBeInTheDocument();
    expect(screen.getByText('49 questions left this month.')).toBeInTheDocument();

    const [url, init] = callArgs(fetchMock, 0);
    expect(url).toBe(
      `/api/public/v1/dashboards/${TOKEN}/assistant?q=How%20is%20revenue%20doing%3F`,
    );
    // Anonymous channel: no credentials of any kind ride along.
    expect(init).toMatchObject({ credentials: 'omit' });
    expect(init?.headers).not.toHaveProperty('Authorization');
  });

  it('renders the spent-allowance state with NO retry affordance', async () => {
    const user = userEvent.setup();
    stubFetch(
      failure(429, 'ai.embed_limit_reached', 'Limit reached', { limit: 50, period: 'month' }),
    );

    await ask(user, 'How is revenue doing?');

    expect(await screen.findByText('Question limit reached')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument();
    expect(screen.getByText(SCOPE)).toBeInTheDocument();
  });

  it('renders the rate-limit state, which IS retryable', async () => {
    const user = userEvent.setup();
    stubFetch(failure(429, 'rate_limit.exceeded', 'Slow down', { retryAfter: 12 }));

    await ask(user, 'How is revenue doing?');

    expect(
      await screen.findByText('Too many questions in a row. Try again in 12 seconds.'),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
  });

  it('renders a generic error with a retry that re-asks the same question', async () => {
    const user = userEvent.setup();
    const fetchMock = stubFetch(
      failure(500, 'server.error', 'boom'),
      jsonResponse(200, { data: { answer: 'Second time lucky.' } }),
    );

    await ask(user, 'How is revenue doing?');
    expect(await screen.findByText('Could not answer right now.')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Try again' }));

    expect(await screen.findByText('Second time lucky.')).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it('caps the question at 500 characters, paste included', async () => {
    const user = userEvent.setup();
    stubFetch();
    const box = (await openPanel(user)) as HTMLTextAreaElement;

    fireEvent.change(box, { target: { value: 'x'.repeat(600) } });

    expect(box.value).toHaveLength(500);
    expect(screen.getByText('500/500')).toBeInTheDocument();
  });

  it('keeps the scope footnote on screen from the empty state onwards', async () => {
    const user = userEvent.setup();
    stubFetch();
    await openPanel(user);

    expect(screen.getByText(SCOPE)).toBeInTheDocument();
    expect(
      screen.getByRole('list', { name: 'Suggested questions' }).querySelectorAll('button'),
    ).toHaveLength(3);
  });
});
