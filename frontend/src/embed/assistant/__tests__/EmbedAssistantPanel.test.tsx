// The embedded assistant (jsdom). What is pinned here is the contract the
// viewer actually feels: a question goes out URL-encoded and its answer comes
// back as readable text; the three 4xx/5xx codes the backend can answer with
// each get their OWN state, and only the spent-allowance one refuses to offer
// a retry; the 500-char cap holds even against a paste; and the scope promise
// ("this dashboard, your filters") is on screen in every one of those states.
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nextProvider } from 'react-i18next';
import { embedI18n } from '../../i18n';
import { useEmbedStore } from '../../store';
import EmbedAssistantPanel from '../EmbedAssistantPanel';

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

function renderPanel() {
  return render(
    <I18nextProvider i18n={embedI18n}>
      <EmbedAssistantPanel />
    </I18nextProvider>,
  );
}

/** Mount, open the dock, return the question box (focus lands there by itself). */
async function openPanel(user: ReturnType<typeof userEvent.setup>) {
  renderPanel();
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
  await embedI18n.changeLanguage('en');
  useEmbedStore.setState({ apiBase: '/api/embed/v1', dashboardUlid: 'DASH1', token: 'tok-1' });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('EmbedAssistantPanel', () => {
  it('asks a question and renders the answer, with the usage hint', async () => {
    const user = userEvent.setup();
    const fetchMock = stubFetch(
      jsonResponse(200, {
        data: { answer: 'Revenue grew 12% over the period.' },
        meta: { usage: { used: 1, limit: 50, remaining: 49 } },
      }),
    );

    await ask(user, 'How is revenue doing?');

    expect(await screen.findByText('Revenue grew 12% over the period.')).toBeInTheDocument();
    // The question stays on screen above its answer (local transcript only).
    expect(screen.getByText('How is revenue doing?')).toBeInTheDocument();
    expect(screen.getByText('49 questions left this month.')).toBeInTheDocument();

    // Single-turn transport: the question travels URL-encoded in `q`, the
    // credential stays in the header.
    const [url, init] = callArgs(fetchMock, 0);
    expect(url).toBe('/api/embed/v1/dashboards/DASH1/assistant?q=How%20is%20revenue%20doing%3F');
    expect(init).toMatchObject({ headers: { Authorization: 'Bearer tok-1' } });
  });

  it('offers suggested questions and the scope footnote before anything is asked', async () => {
    const user = userEvent.setup();
    stubFetch();
    await openPanel(user);

    expect(
      screen.getByRole('list', { name: 'Suggested questions' }).querySelectorAll('button'),
    ).toHaveLength(3);
    expect(screen.getByText(SCOPE)).toBeInTheDocument();
  });

  it('renders the spent-allowance state with NO retry affordance', async () => {
    const user = userEvent.setup();
    stubFetch(
      failure(429, 'ai.embed_limit_reached', 'Limit reached', { limit: 50, period: 'month' }),
    );

    await ask(user, 'How is revenue doing?');

    expect(await screen.findByText('Question limit reached')).toBeInTheDocument();
    expect(
      screen.getByText(
        'You have used all 50 questions for this month. The allowance renews automatically next period.',
      ),
    ).toBeInTheDocument();
    // Not retryable: the allowance is spent, not flaky.
    expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument();
    // …and the scope promise survives the failure.
    expect(screen.getByText(SCOPE)).toBeInTheDocument();
  });

  it('renders the rate-limit state with the wait it was given', async () => {
    const user = userEvent.setup();
    stubFetch(failure(429, 'rate_limit.exceeded', 'Slow down', { retryAfter: 12 }));

    await ask(user, 'How is revenue doing?');

    expect(
      await screen.findByText('Too many questions in a row. Try again in 12 seconds.'),
    ).toBeInTheDocument();
    // This one IS retryable — it is a pace problem, not a quota one.
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
    expect(screen.getByText(SCOPE)).toBeInTheDocument();
  });

  it('renders the unavailable state', async () => {
    const user = userEvent.setup();
    stubFetch(failure(503, 'ai.embed_unavailable', 'Down'));

    await ask(user, 'How is revenue doing?');

    expect(
      await screen.findByText('The assistant is unavailable at the moment.'),
    ).toBeInTheDocument();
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
    expect(callArgs(fetchMock, 1)[0]).toBe(callArgs(fetchMock, 0)[0]);
  });

  it('hides the whole affordance when the capability is revoked mid-session', async () => {
    const user = userEvent.setup();
    stubFetch(failure(403, 'ai.embed_disabled', 'Disabled'));

    await ask(user, 'How is revenue doing?');

    await waitFor(() => {
      expect(
        screen.queryByRole('button', { name: 'Open the dashboard assistant' }),
      ).not.toBeInTheDocument();
    });
  });

  it('caps the question at 500 characters, paste included, and shows the counter', async () => {
    const user = userEvent.setup();
    stubFetch();
    const box = (await openPanel(user)) as HTMLTextAreaElement;

    // fireEvent bypasses the maxLength attribute the way a paste does — the
    // component has to clamp on its own.
    fireEvent.change(box, { target: { value: 'x'.repeat(600) } });

    expect(box.value).toHaveLength(500);
    expect(screen.getByText('500/500')).toBeInTheDocument();
  });

  it('closes on Escape', async () => {
    const user = userEvent.setup();
    stubFetch();
    await openPanel(user);
    expect(screen.getByRole('dialog', { name: 'Assistant' })).toBeInTheDocument();

    await user.keyboard('{Escape}');

    expect(screen.queryByRole('dialog', { name: 'Assistant' })).not.toBeInTheDocument();
  });
});
