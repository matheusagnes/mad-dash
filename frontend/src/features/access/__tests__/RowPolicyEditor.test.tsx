import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { RowPolicyEditor } from '../components/RowPolicyEditor';
import { draftRules, serializeRules, type RowPolicyDocument } from '../row-policy';

const server = setupTestServer();
const path = '*/api/v1/datasources/source/row-policy';
const fixture: RowPolicyDocument = {
  source: { ulid: 'source', name: 'Sales database' },
  enabled: false,
  roleAttribute: null,
  connectionReviewed: false,
  baseline: 'baseline-1',
  rules: [],
  invalidStoredRules: false,
  defaultSchema: 'main',
  schemaAvailable: true,
  tables: [
    {
      name: 'orders',
      type: 'table',
      eligible: true,
      columns: [
        { name: 'customer_id', type: 'INTEGER', inputKind: 'text' },
        { name: 'active', type: 'BOOLEAN', inputKind: 'boolean' },
      ],
    },
  ],
  members: [{ ulid: 'ana', name: 'Ana', email: 'ana@example.com', role: 'editor', active: true }],
  groups: [{ ulid: 'sales', name: 'Sales' }],
};
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

async function enterRule() {
  const user = userEvent.setup();
  await screen.findByText('Sales database');
  await user.selectOptions(screen.getByRole('combobox', { name: 'Adicionar tabela' }), 'orders');
  await user.click(screen.getByRole('button', { name: 'Adicionar' }));
  await user.selectOptions(
    screen.getByRole('combobox', { name: 'Coluna de acesso' }),
    'customer_id',
  );
  await user.click(screen.getByRole('button', { name: 'Adicionar pessoa ou grupo' }));
  await user.selectOptions(screen.getByRole('combobox', { name: 'Pessoa ou grupo' }), 'user:ana');
  await user.type(
    screen.getByRole('textbox', { name: 'Valores permitidos' }),
    '9007199254740993\n2',
  );
  return user;
}

describe('reviewed row rule editor', () => {
  it('reviews explicit people and exact values, then saves only the reviewed payload', async () => {
    let reviewInput: unknown;
    let savedInput: unknown;
    const close = vi.fn();
    server.use(
      http.get(path, () => HttpResponse.json({ data: fixture })),
      http.post(`${path}/review`, async ({ request }) => {
        reviewInput = await request.json();
        return HttpResponse.json({
          data: { reviewToken: 'token-1', rulesCount: 1, enabled: false },
        });
      }),
      http.put(path, async ({ request }) => {
        savedInput = await request.json();
        return HttpResponse.json({ data: { rulesCount: 1, enabled: false } });
      }),
    );
    renderWithProviders(<RowPolicyEditor source="source" onClose={close} />);
    const user = await enterRule();
    expect(screen.getByText('Regras preparadas · ainda não valem')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Salvar/ })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Revisar regras' }));
    await screen.findByRole('heading', { name: 'Revise quem poderá acessar os dados' });
    const expected = {
      baseline: 'baseline-1',
      rules: [
        {
          name: 'orders',
          schema: null,
          mode: 'filter',
          column: 'customer_id',
          grants: [{ user: 'ana', values: ['9007199254740993', '2'] }],
        },
      ],
    };
    expect(reviewInput).toEqual(expected);
    expect(screen.getByText('Ana · Pessoa')).toBeInTheDocument();
    expect(screen.getByText('"9007199254740993", "2"')).toBeInTheDocument();
    expect(savedInput).toBeUndefined();
    await user.click(screen.getByRole('button', { name: 'Salvar regras revisadas' }));
    await waitFor(() => expect(close).toHaveBeenCalledOnce());
    expect(savedInput).toEqual({ ...expected, reviewToken: 'token-1' });
  });

  it('opens a whole table to some, and the other tables at once', async () => {
    let sent: { rules: unknown[] } | undefined;
    const more = ['costs', 'people'].map((name) => ({ ...fixture.tables[0], name }));
    server.use(
      http.get(path, () =>
        HttpResponse.json({ data: { ...fixture, tables: [...fixture.tables, ...more] } }),
      ),
      http.post(`${path}/review`, async ({ request }) => {
        sent = (await request.json()) as typeof sent;
        return HttpResponse.json({ data: { reviewToken: 'token-1' } });
      }),
    );
    renderWithProviders(<RowPolicyEditor source="source" onClose={() => {}} />);
    const user = userEvent.setup();
    await screen.findByText('Sales database');
    await user.selectOptions(screen.getByRole('combobox', { name: 'Adicionar tabela' }), 'orders');
    await user.click(screen.getByRole('button', { name: 'Adicionar' }));
    await user.selectOptions(screen.getByRole('combobox', { name: 'Linhas permitidas' }), 'chosen');
    await user.selectOptions(screen.getByRole('combobox', { name: /^Pessoas/ }), 'ana');
    await user.selectOptions(screen.getByRole('combobox', { name: 'Para quem' }), 'sales');
    await user.click(screen.getByRole('button', { name: 'Abrir' }));
    await user.click(screen.getByRole('button', { name: 'Revisar regras' }));
    await screen.findByRole('heading', { name: 'Revise quem poderá acessar os dados' });
    const whole = (name: string, who: object) => ({
      name,
      schema: null,
      mode: 'chosen',
      grants: [{ ...who, values: [] }],
    });
    expect(sent?.rules).toMatchObject([
      whole('orders', { user: 'ana' }),
      whole('costs', { group: 'sales' }),
      whole('people', { group: 'sales' }),
    ]);
    expect(screen.getByText('A tabela inteira, só para: Ana')).toBeInTheDocument();
  });

  it('gives rows by attribute, opens every row to a group and hides a column', async () => {
    let sent: unknown;
    server.use(
      http.get(path, () => HttpResponse.json({ data: fixture })),
      http.get('*/api/v1/organizations/current/attributes', () =>
        HttpResponse.json({ data: [{ name: 'seller_code', members: 3 }] }),
      ),
      http.post(`${path}/review`, async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json({ data: { reviewToken: 'token-1' } });
      }),
    );
    renderWithProviders(<RowPolicyEditor source="source" onClose={() => {}} />);
    const user = await enterRule();
    await user.type(
      screen.getByRole('combobox', { name: 'Atributo da pessoa (opcional)' }),
      'seller_code',
    );
    await user.selectOptions(
      screen.getByRole('combobox', { name: 'Pessoa ou grupo' }),
      'group:sales',
    );
    await user.click(screen.getByRole('checkbox', { name: 'Vê todas as linhas' }));
    expect(screen.queryByRole('textbox', { name: 'Valores permitidos' })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Esconder uma coluna' }));
    await user.selectOptions(screen.getByRole('combobox', { name: 'Coluna a esconder' }), 'active');
    await user.click(screen.getByRole('checkbox', { name: 'Sales' }));
    await user.click(screen.getByRole('button', { name: 'Revisar regras' }));
    expect(
      await screen.findByText('Coluna active: escondida de todos, menos de Sales.'),
    ).toBeInTheDocument();
    expect(screen.getByText(/Valor do atributo seller_code/)).toBeInTheDocument();
    expect(sent).toEqual({
      baseline: 'baseline-1',
      rules: [
        {
          name: 'orders',
          schema: null,
          mode: 'filter',
          column: 'customer_id',
          attribute: 'seller_code',
          grants: [{ group: 'sales', every: true, values: [] }],
          hidden: [{ column: 'active', everyone: true, groups: ['sales'] }],
        },
      ],
    });
  });

  it('keeps edits after a conflict and requires explicit reload before retrying', async () => {
    let gets = 0;
    server.use(
      http.get(path, () =>
        HttpResponse.json({
          data: { ...fixture, baseline: ++gets > 1 ? 'baseline-2' : 'baseline-1' },
        }),
      ),
      http.post(`${path}/review`, () =>
        HttpResponse.json(
          { error: { code: 'validation.failed', message: 'stale' } },
          { status: 409 },
        ),
      ),
    );
    renderWithProviders(<RowPolicyEditor source="source" onClose={() => {}} />);
    const user = await enterRule();
    await user.click(screen.getByRole('button', { name: 'Revisar regras' }));
    await screen.findByRole('alert');
    expect(screen.getByRole('textbox', { name: 'Valores permitidos' })).toHaveValue(
      '9007199254740993\n2',
    );
    expect(screen.getByRole('button', { name: 'Revisar regras' })).toBeDisabled();
    await user.click(
      screen.getByRole('button', { name: 'Carregar versão atual e descartar edição' }),
    );
    await waitFor(() =>
      expect(screen.queryByRole('textbox', { name: 'Valores permitidos' })).not.toBeInTheDocument(),
    );
    expect(screen.getByRole('button', { name: 'Revisar regras' })).toBeEnabled();
    expect(gets).toBe(2);
  });

  it('invalidates a review when returning to edit and makes all-row access explicit', async () => {
    const inputs: unknown[] = [];
    server.use(
      http.get(path, () => HttpResponse.json({ data: fixture })),
      http.post(`${path}/review`, async ({ request }) => {
        inputs.push(await request.json());
        return HttpResponse.json({ data: { reviewToken: 'token' } });
      }),
    );
    renderWithProviders(<RowPolicyEditor source="source" onClose={() => {}} />);
    const user = await enterRule();
    await user.click(screen.getByRole('button', { name: 'Revisar regras' }));
    await user.click(await screen.findByRole('button', { name: 'Voltar à edição' }));
    expect(
      screen.queryByRole('button', { name: 'Salvar regras revisadas' }),
    ).not.toBeInTheDocument();
    await user.selectOptions(screen.getByRole('combobox', { name: 'Linhas permitidas' }), 'all');
    expect(screen.getByText(/Todas as linhas desta tabela ficam disponíveis/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Revisar regras' }));
    await screen.findByRole('heading', { name: 'Revise quem poderá acessar os dados' });
    expect(inputs[1]).toEqual({
      baseline: 'baseline-1',
      rules: [{ name: 'orders', schema: null, mode: 'all' }],
    });
  });

  it('permits reviewing removal when metadata is offline and shows live effects', async () => {
    let input: unknown;
    server.use(
      http.get(path, () =>
        HttpResponse.json({
          data: {
            ...fixture,
            enabled: true,
            schemaAvailable: false,
            tables: [],
            rules: [{ name: 'orders', mode: 'all' }],
          },
        }),
      ),
      http.post(`${path}/review`, async ({ request }) => {
        input = await request.json();
        return HttpResponse.json({ data: { reviewToken: 'token' } });
      }),
    );
    renderWithProviders(<RowPolicyEditor source="source" onClose={() => {}} />);
    const user = userEvent.setup();
    await screen.findByText('Regras em uso');
    expect(screen.getByRole('combobox', { name: 'Adicionar tabela' })).toBeDisabled();
    await user.click(screen.getByRole('button', { name: 'Remover tabela' }));
    await user.click(screen.getByRole('button', { name: 'Revisar regras' }));
    await screen.findByRole('heading', { name: 'Revise quem poderá acessar os dados' });
    expect(input).toEqual({ baseline: 'baseline-1', rules: [] });
    expect(
      screen.getByText(/substituirá todas as regras salvas desta conexão \(0 tabela\)/),
    ).toBeInTheDocument();
  });

  it('focuses an actionable type error without losing the entered values', async () => {
    server.use(
      http.get(path, () => HttpResponse.json({ data: fixture })),
      http.post(`${path}/review`, () =>
        HttpResponse.json(
          {
            error: {
              code: 'validation.failed',
              message: 'private internal detail',
              details: {
                reason: 'row_policy_value_type_mismatch',
                field: 'rules.0.grants.0.values.1',
              },
            },
          },
          { status: 422 },
        ),
      ),
    );
    renderWithProviders(<RowPolicyEditor source="source" onClose={() => {}} />);
    const user = await enterRule();
    await user.click(screen.getByRole('button', { name: 'Revisar regras' }));
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Um valor não corresponde ao tipo ou limite da coluna.');
    expect(alert).toHaveTextContent('(orders)');
    expect(alert).toHaveFocus();
    expect(screen.queryByText('private internal detail')).not.toBeInTheDocument();
    expect(screen.getByRole('textbox', { name: 'Valores permitidos' })).toHaveValue(
      '9007199254740993\n2',
    );
  });

  it('preserves untouched stored values and converts only edited boolean fields', () => {
    const original = [
      {
        name: 'orders',
        mode: 'filter' as const,
        column: 'active',
        grants: [{ user: 'ana', values: [true, false, '', 'multi\nline', 1e-8] }],
      },
    ];
    const draft = draftRules(original);
    expect(serializeRules(draft, fixture.tables)[0].grants).toEqual(original[0].grants);
    draft[0].grants[0].text = 'true\nfalse\n\ninvalid';
    expect(serializeRules(draft, fixture.tables)[0].grants?.[0].values).toEqual([
      true,
      false,
      'invalid',
    ]);
    draft[0].column = 'customer_id';
    draft[0].grants[0].text = ' 001 \n9007199254740993';
    expect(serializeRules(draft, fixture.tables)[0].grants?.[0].values).toEqual([
      ' 001 ',
      '9007199254740993',
    ]);
  });

  it('previews reviewed rules and clears the sample when selecting another person', async () => {
    let input: unknown;
    const doc = {
      ...fixture,
      members: [
        ...fixture.members,
        { ulid: 'bea', name: 'Bea', email: 'bea@example.com', role: 'viewer', active: true },
      ],
    };
    server.use(
      http.get(path, () => HttpResponse.json({ data: doc })),
      http.post(`${path}/review`, () => HttpResponse.json({ data: { reviewToken: 'reviewed' } })),
      http.post(`${path}/preview`, async ({ request }) => {
        input = await request.json();
        return HttpResponse.json({
          data: {
            person: 'ana',
            tableIndex: 0,
            mode: 'filtered',
            columns: [{ name: 'customer_id', type: 'number' }],
            rows: [['Allowed customer']],
            meta: { limit: 20, rowCount: 1, truncated: false, truncatedCells: 0 },
          },
        });
      }),
    );
    renderWithProviders(<RowPolicyEditor source="source" onClose={() => {}} />);
    const user = await enterRule();
    await user.click(screen.getByRole('button', { name: 'Revisar regras' }));
    const select = await screen.findByRole('combobox', { name: 'Pessoa para testar' });
    expect(screen.getByRole('button', { name: 'Testar acesso' })).toBeDisabled();
    await user.selectOptions(select, 'ana');
    await user.click(screen.getByRole('button', { name: 'Testar acesso' }));
    await screen.findByRole('cell', { name: 'Allowed customer' });
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Testar acesso' })).toHaveFocus(),
    );
    expect(input).toMatchObject({
      person: 'ana',
      tableIndex: 0,
      baseline: 'baseline-1',
      reviewToken: 'reviewed',
      rules: [{ name: 'orders', grants: [{ user: 'ana', values: ['9007199254740993', '2'] }] }],
    });
    expect(
      screen.getByText(
        'Esta pessoa vê só as linhas permitidas a ela, aos seus grupos e ao seu atributo.',
      ),
    ).toBeInTheDocument();
    await user.selectOptions(select, 'bea');
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Voltar à edição' }));
    expect(screen.queryByRole('combobox', { name: 'Pessoa para testar' })).not.toBeInTheDocument();
  });

  it('refuses saving a stale preview and keeps the reviewed proposal available', async () => {
    server.use(
      http.get(path, () => HttpResponse.json({ data: fixture })),
      http.post(`${path}/review`, () => HttpResponse.json({ data: { reviewToken: 'reviewed' } })),
      http.post(`${path}/preview`, () =>
        HttpResponse.json(
          { error: { code: 'validation.failed', message: 'private detail' } },
          { status: 409 },
        ),
      ),
    );
    renderWithProviders(<RowPolicyEditor source="source" onClose={() => {}} />);
    const user = await enterRule();
    await user.click(screen.getByRole('button', { name: 'Revisar regras' }));
    await user.selectOptions(
      await screen.findByRole('combobox', { name: 'Pessoa para testar' }),
      'ana',
    );
    await user.click(screen.getByRole('button', { name: 'Testar acesso' }));
    await screen.findByRole('alert');
    expect(screen.getByRole('button', { name: 'Salvar regras revisadas' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Testar acesso' })).toBeDisabled();
    expect(screen.getByText('"9007199254740993", "2"')).toBeInTheDocument();
    expect(screen.queryByText('private detail')).not.toBeInTheDocument();
  });
});
