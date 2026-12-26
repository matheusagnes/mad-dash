import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter } from 'react-router';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { ChangesNotice } from '../components/ChangesNotice';
import type { LakeChange, LakeTable } from '../types';
import { makeTable } from './fixtures';

const server = setupTestServer();
const change = (edited: Partial<LakeChange>): LakeChange => ({
  kind: 'new',
  name: 'cupom',
  native: 'text',
  type: 'VARCHAR',
  was: '',
  like: '',
  personal: '',
  needed: false,
  ...edited,
});

function open(changes: LakeChange[], edited: Partial<LakeTable> = {}) {
  const asked: unknown[] = [];
  server.use(
    http.post('*/api/v1/lake/tables/:ulid/changes', async ({ request }) => {
      asked.push(await request.json());
      return HttpResponse.json({ data: makeTable() });
    }),
  );
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <ChangesNotice table={makeTable({ changes, ...edited })} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return asked;
}
const actions = () => [
  ...screen.queryAllByRole('button').map((one) => one.textContent),
  ...screen.queryAllByRole('link').map((one) => one.textContent),
];

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('a column that is another at the origin', () => {
  it('says that a column stays empty when all of the rows come again', () => {
    open([change({ kind: 'gone' })], { mode: 'whole' });
    expect(actions()).toContain('Manter a coluna, vazia');
  });

  it('is nothing to see when none is', () => {
    open([]);
    expect(screen.queryByRole('region')).not.toBeInTheDocument();
  });

  it.each<[string, Partial<LakeChange>, RegExp, string[]]>([
    ['new', {}, /cupom é nova na origem \(texto\)/, ['Copiar também', 'Não copiar']],
    [
      'new and personal',
      { personal: 'document' },
      /dado pessoal: Documento/,
      ['Não copiar', 'Rever as colunas'],
    ],
    ['gone', { kind: 'gone' }, /não existe mais/, ['Manter no lake', 'Tirar do lake']],
    [
      'gone with another name',
      { kind: 'gone', like: 'voucher' },
      /agora ela se chama voucher/,
      ['É a mesma, com outro nome', 'Manter no lake', 'Tirar do lake'],
    ],
    ['gone and needed', { kind: 'gone', needed: true }, /então parou/, ['Rever as colunas']],
    [
      'of another type',
      { kind: 'type', was: 'DECIMAL(10,2)' },
      /era número com casas decimais e agora é texto \(text\)/,
      ['Aceitar o novo tipo', 'Tirar do lake'],
    ],
    [
      'of a type that is not copied',
      { kind: 'type', type: '', native: 'blob' },
      /agora é blob, que não dá para copiar/,
      ['Tirar do lake', 'Rever as colunas'],
    ],
  ])('that is %s says so, and what can be done', (_, edited, said, may) => {
    open([change(edited)]);
    expect(screen.getByText(said)).toBeVisible();
    expect(actions()).toEqual(may);
  });

  it('is decided at once, except for what cannot be undone', async () => {
    const asked = open([change({ kind: 'gone' })]);
    await userEvent.click(screen.getByRole('button', { name: 'Tirar do lake' }));
    const dialog = await screen.findByRole('alertdialog', { name: 'Tirar cupom do lake?' });
    expect(dialog).toHaveTextContent('não dá para copiar de novo');
    expect(asked).toEqual([]);
    await userEvent.click(within(dialog).getByRole('button', { name: 'Tirar do lake' }));
    await waitFor(() => expect(asked).toEqual([{ column: 'cupom', decision: 'remove' }]));
    await userEvent.click(screen.getByRole('button', { name: 'Manter no lake' }));
    await waitFor(() => expect(asked).toHaveLength(2));
  });

  it('waits for the copy that is going on', () => {
    open([change({})], { state: 'running' });
    expect(screen.getByText(/assim que a cópia terminar/)).toBeVisible();
    expect(screen.getByRole('button', { name: 'Copiar também' })).toBeDisabled();
  });
});
