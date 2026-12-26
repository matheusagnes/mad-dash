import { screen, within } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { Route, Routes } from 'react-router';
import { beforeAll, beforeEach, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import type { Health } from '../api';
import { HealthPage } from '../HealthPage';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() =>
  server.use(http.get('*/api/v1/connectors/accounts', () => HttpResponse.json({ data: [] }))),
);

const health: Health = {
  score: 63,
  grade: 'fair',
  since: '2026-01-04',
  until: '2026-01-31',
  currency: 'BRL',
  adAccountUlid: null,
  findings: [
    {
      code: 'campaign_without_results',
      severity: 'high',
      points: 25,
      title: 'Uma campanha gasta e não traz resultado',
      advice: 'Pause a campanha.',
      campaign: { id: '7', name: 'Verão <b>' },
      evidence: [
        { name: 'spend', label: 'Investimento', value: 280, unit: 'money', text: 'R$ 280,00' },
      ],
      since: '2026-01-04',
      until: '2026-01-31',
      fix: 'pause',
    },
  ],
  checks: [
    { code: 'campaign_without_results', title: 'Regra A', looks: 'Quando', result: 'found' },
    { code: 'sells_less_than_it_spends', title: 'Regra B', looks: 'Quando', result: 'not_given' },
  ],
};

function open(answer: Partial<Health> | null) {
  server.use(
    http.get('*/api/v1/connectors/accounts/A1/health', () =>
      answer === null
        ? HttpResponse.json(
            { error: { code: 'resource.not_found', message: 'Not found.' } },
            { status: 404 },
          )
        : HttpResponse.json({ data: { ...health, ...answer } }),
    ),
  );
  renderWithProviders(
    <Routes>
      <Route path="/connectors/:ulid/health" element={<HealthPage />} />
    </Routes>,
    { route: '/connectors/A1/health' },
  );
}

it('shows the score, what caused it and which rules could not look', async () => {
  open({});
  expect(await screen.findByRole('region', { name: 'Nota' })).toHaveTextContent(
    '63 / 100Pede atenção4 de jan. de 2026 a 31 de jan. de 2026',
  );
  const findings = within(screen.getByRole('region', { name: 'O que olhar' }));
  expect(findings.getByText('Campanha: Verão <b>')).toBeInTheDocument();
  expect(findings.getByText('R$ 280,00')).toBeInTheDocument();
  expect(findings.getByText('−25 pontos')).toBeInTheDocument();
  expect(screen.getByRole('region', { name: 'Como a nota é feita' })).toHaveTextContent(
    'A rede não informa, ou não é lido',
  );
});

it('does not say zero when there is too little to judge', async () => {
  open({ score: null, grade: null, findings: [] });
  expect(await screen.findByText('Ainda sem nota')).toBeInTheDocument();
  expect(screen.queryByText('Nada para olhar')).not.toBeInTheDocument();
});

it('says when the account has no health', async () => {
  open(null);
  expect(await screen.findByRole('alert')).toBeInTheDocument();
});

it('opens the change that mends it, only where people may change the ads', async () => {
  open({});
  await screen.findByText('Uma campanha gasta e não traz resultado');
  expect(screen.queryByRole('link', { name: /Pausar/ })).toBeNull();
});

it('takes the campaign with it', async () => {
  open({ adAccountUlid: 'AD1' });
  expect(await screen.findByRole('link', { name: /Pausar/ })).toHaveAttribute(
    'href',
    '/campaigns/new?account=AD1&kind=pause&campaign=7',
  );
});
