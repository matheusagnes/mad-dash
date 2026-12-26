import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { ProtectionDialog } from '../components/ProtectionDialog';

const server = setupTestServer();
const policy = '*/api/v1/datasources/source/row-policy';
const source = {
  ulid: 'source',
  name: 'Sales',
  engine: 'pgsql',
  resourceRestricted: false,
  review: 'unreviewed' as const,
  seal: 'seal',
  managedStorage: false,
  models: [],
  analyses: [],
  publications: [],
};
const answers = (roleAttribute: string | null, sent: unknown[] = []) =>
  server.use(
    http.get(policy, () =>
      HttpResponse.json({ data: { baseline: 'b', rules: [], roleAttribute, enabled: true } }),
    ),
    http.get('*/api/v1/organizations/current/attributes', () => HttpResponse.json({ data: [] })),
    http.put(`${policy}/protection`, async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ data: {} });
    }),
  );

beforeAll(async () => {
  await i18n.changeLanguage('en');
});

it('protects with the roles of the database, by the attribute that has them', async () => {
  const sent: unknown[] = [];
  answers(null, sent);
  const user = userEvent.setup();
  renderWithProviders(<ProtectionDialog source={source} others={[]} onClose={() => {}} />);
  await user.click(await screen.findByRole('radio', { name: /What the database lets/ }));
  const save = screen.getByRole('button', { name: 'Protect with the roles' });
  const attribute = screen.getByLabelText('Attribute with the name of the role');
  expect(save).toBeDisabled();
  await user.type(attribute, 'DB role');
  expect(save).toBeDisabled();
  await user.clear(attribute);
  await user.type(attribute, 'db_role');
  await user.click(save);
  await waitFor(() =>
    expect(sent).toEqual([{ mode: 'roles', roleAttribute: 'db_role', baseline: 'b', open: [] }]),
  );
});

it('shows what was chosen before', async () => {
  answers('db_role');
  renderWithProviders(
    <ProtectionDialog
      source={{ ...source, review: 'restricted' }}
      others={[]}
      onClose={() => {}}
    />,
  );
  expect(await screen.findByRole('radio', { name: /What the database lets/ })).toBeChecked();
  expect(screen.getByLabelText('Attribute with the name of the role')).toHaveValue('db_role');
});

it('has no roles in a database that cannot keep a query in one', async () => {
  answers(null);
  renderWithProviders(
    <ProtectionDialog source={{ ...source, engine: 'mysql' }} others={[]} onClose={() => {}} />,
  );
  await screen.findByRole('radio', { name: /Only what the rules/ });
  expect(screen.queryByRole('radio', { name: /What the database lets/ })).not.toBeInTheDocument();
});
