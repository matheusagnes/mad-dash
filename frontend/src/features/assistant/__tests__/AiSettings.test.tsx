import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import type { LlmAccount } from '../api';
import { AiSettings } from '../components/AiSettings';
import { accountsOf, openRouter, renderWithProviders } from './test-utils';

const server = setupTestServer(membership('viewer'));

function membership(role: 'admin' | 'viewer') {
  return http.get('*/api/v1/auth/me', () =>
    HttpResponse.json({
      data: {
        user: { ulid: '01J0000000000000000000USR1', name: 'Ana', email: 'ana@example.com' },
        organizations: [
          {
            ulid: '01J0000000000000000000ORG1',
            name: 'Acme BI',
            slug: 'acme-bi',
            role,
            current: true,
          },
        ],
      },
    }),
  );
}

function has(accounts: LlmAccount[]) {
  server.use(
    http.get('*/api/v1/me/llm-keys', () => HttpResponse.json({ data: accounts })),
    http.get('*/api/v1/me/llm-keys/:provider/models', () =>
      HttpResponse.json({ data: [{ id: 'some/model', label: 'Some model' }] }),
    ),
  );
}

const show = () => renderWithProviders(<AiSettings open onOpenChange={() => {}} />);

beforeAll(async () => {
  await i18n.changeLanguage('en');
});

describe('AiSettings', () => {
  it('starts with the account in use, and never shows its key', async () => {
    has(accountsOf({ openrouter: openRouter }));
    show();
    expect(await screen.findByLabelText('Provider')).toHaveValue('openrouter');
    expect(screen.getByRole('option', { name: 'OpenRouter (in use)' })).toBeInTheDocument();
    const key = screen.getByLabelText<HTMLInputElement>('API key');
    expect(key.type).toBe('password');
    expect(key).toHaveValue('');
    expect(key.placeholder).toContain('…9f2c');
    expect(screen.getByLabelText('Model')).toHaveValue('minimax/minimax-m2');
    await waitFor(() => expect(document.querySelector('option[value="some/model"]')).not.toBeNull());
  });

  it('asks for the address, and tells that the key does not go along', async () => {
    has(accountsOf({ compatible: { ready: true, hasKey: true, place: 'http://old.lan/v1' } }));
    const sent = vi.fn();
    server.use(
      http.put('*/api/v1/me/llm-keys/compatible', async ({ request }) => {
        sent(await request.json());
        return HttpResponse.json(
          { error: { code: 'validation.failed', message: '', details: { place: ['insecure'] } } },
          { status: 422 },
        );
      }),
    );
    show();
    await userEvent.selectOptions(await screen.findByLabelText('Provider'), 'compatible');
    const address = screen.getByLabelText('Address of the server');
    await userEvent.clear(address);
    await userEvent.type(address, 'http://models.example.com/v1');
    expect(screen.getByText(/does not go to another address/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(/Without https/);
    expect(sent).toHaveBeenCalledWith({ place: 'http://models.example.com/v1' });
  });

  it('says what each model can do', async () => {
    has(accountsOf({ openrouter: openRouter }));
    server.use(
      http.post('*/api/v1/me/llm-keys/openrouter/test', () =>
        HttpResponse.json({
          data: [
            { model: 'big', answers: true, tools: true },
            { model: 'small', answers: true, tools: false },
            { model: 'gone', answers: false, tools: false, problem: 'model_unavailable' },
          ],
        }),
      ),
    );
    show();
    await userEvent.click(await screen.findByRole('button', { name: 'Test' }));
    expect(await screen.findByText('It answers and can use tools.')).toBeInTheDocument();
    expect(screen.getByText(/cannot use tools/)).toBeInTheDocument();
    expect(screen.getByText('The provider does not have this model.')).toBeInTheDocument();
  });

  it('chooses the account to use among the ones that are ready', async () => {
    has(accountsOf({ openrouter: openRouter, anthropic: { ready: true, hasKey: true } }));
    const sent = vi.fn();
    server.use(
      http.put('*/api/v1/me/llm-keys/anthropic', async ({ request }) => {
        sent(await request.json());
        return HttpResponse.json({ data: {} });
      }),
    );
    show();
    await userEvent.selectOptions(await screen.findByLabelText('Provider'), 'anthropic');
    await userEvent.click(screen.getByRole('button', { name: 'Use this one' }));
    await waitFor(() => expect(sent).toHaveBeenCalledWith({ use: true }));
  });

  it('shows the way to the settings of the organization only to an administrator', async () => {
    has(accountsOf());
    const { unmount } = show();
    await screen.findByLabelText('Provider');
    expect(screen.queryByRole('link')).not.toBeInTheDocument();
    unmount();

    server.use(membership('admin'));
    show();
    expect(await screen.findByRole('link', { name: 'Settings, Assistant' })).toHaveAttribute(
      'href',
      '/settings/assistant',
    );
  });

  it('offers to try again when the accounts do not come', async () => {
    server.use(
      http.get('*/api/v1/me/llm-keys', () => HttpResponse.json({}, { status: 500 })),
    );
    show();
    expect(await screen.findByRole('alert')).toHaveTextContent('could not be loaded');
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
  });
});
