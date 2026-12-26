import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { renderWithProviders } from '../__tests__/test-utils';
import { DuplicateDialog } from './DuplicateDialog';

const sent: unknown[] = [];

setupTestServer(
  http.get('*/api/v1/collections', () =>
    HttpResponse.json({ data: [{ ulid: 'open', name: 'Aberta', counts: {}, parentUlid: null }] }),
  ),
  http.post('*/api/v1/dashboards/board/copies', async ({ request }) => {
    const body = (await request.json()) as { confirmAccess?: boolean };
    sent.push(body);
    return body.confirmAccess
      ? HttpResponse.json({ data: { ulid: 'copy' } }, { status: 201 })
      : HttpResponse.json(
          { error: { code: 'access.opens', message: '', details: { everybody: true, people: 9 } } },
          { status: 409 },
        );
  }),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('copies out of a folder that the member only reads, after a yes', async () => {
  const user = userEvent.setup();
  const onClose = vi.fn();
  const collection = {
    ulid: 'closed',
    name: 'Diretoria',
    color: null,
    permissions: { canEdit: false, canManageAccess: false },
  };
  renderWithProviders(
    <DuplicateDialog dashboard={{ ulid: 'board', name: 'Resumo', collection }} onClose={onClose} />,
  );
  expect(screen.getByLabelText('Nome')).toHaveValue('Resumo (cópia)');
  // It cannot stay where it is, so the member says where.
  expect(screen.getByRole('button', { name: 'Duplicar' })).toBeDisabled();
  await user.click(screen.getByRole('radio', { name: /Copiar os cartões também/ }));
  await user.click(await screen.findByRole('radio', { name: 'Aberta' }));
  await user.click(screen.getByRole('button', { name: 'Duplicar' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('todos da organização');
  await user.click(screen.getByRole('button', { name: 'Duplicar mesmo assim' }));
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  const how = { name: 'Resumo (cópia)', copyCards: true, collectionUlid: 'open' };
  expect(sent).toEqual([how, { ...how, confirmAccess: true }]);
});
