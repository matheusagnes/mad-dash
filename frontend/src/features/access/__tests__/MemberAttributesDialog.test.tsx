import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import type { MemberAttribute } from '../attributes';
import { MemberAttributesDialog } from '../components/MemberAttributesDialog';

const path = '*/api/v1/organizations/members/ana/attributes';
const known: MemberAttribute[] = [
  { name: 'region', values: ['north'], source: 'local', used: true },
  { name: 'region', values: ['south'], source: 'scim', used: false },
  { name: 'region', values: ['west'], source: 'ldap', used: false },
  { name: 'seller_code', values: ['7'], source: 'saml', used: true },
];
let sent: unknown;
setupTestServer(
  http.get('*/api/v1/organizations/current/attributes', () => HttpResponse.json({ data: [] })),
  http.get(path, () => HttpResponse.json({ data: known })),
  http.put(path, async ({ request }) => {
    sent = await request.json();
    return HttpResponse.json({ data: [] });
  }),
);
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('attributes of a member', () => {
  it('says that a value written here covers the one of the directory, until it is removed', async () => {
    const close = vi.fn();
    renderWithProviders(
      <MemberAttributesDialog member={{ ulid: 'ana', name: 'Ana' }} onClose={close} />,
    );
    const user = userEvent.setup();
    expect(await screen.findByText(/cobre o que veio do SCIM: south/)).toBeInTheDocument();
    expect(screen.getAllByText(/coberto por: escrito aqui/)).toHaveLength(2);
    expect(screen.getByText(/SAML · em uso/)).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Remover atributo' }));
    expect(screen.getByText(/SCIM · em uso/)).toBeInTheDocument();
    expect(screen.getByText(/LDAP · coberto por: SCIM/)).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Adicionar atributo' }));
    const name = screen.getByRole('combobox', { name: 'Nome' });
    const save = screen.getByRole('button', { name: 'Salvar atributos' });
    await user.type(name, 'Seller Code');
    expect(save).toBeDisabled();
    await user.clear(name);
    await user.type(name, 'seller_code');
    expect(screen.getByText(/não vê nenhuma linha/)).toBeInTheDocument();
    await user.type(screen.getByRole('textbox', { name: 'Valores, um por linha' }), '0042\n 9 ');
    await user.click(save);
    await waitFor(() => expect(close).toHaveBeenCalledOnce());
    expect(sent).toEqual({ attributes: [{ name: 'seller_code', values: ['0042', '9'] }] });
  });
});
