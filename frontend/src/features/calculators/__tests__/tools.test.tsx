import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { resultsOf } from '../calculators';
import { ToolsPage } from '../ToolsPage';
import { marked, tidy } from '../utm';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const utm = { source: 'google', medium: 'cpc', campaign: 'natal', term: '', content: '' };
const MARKS = 'utm_source=google&utm_medium=cpc&utm_campaign=natal';

describe('links with marks', () => {
  it('keeps what the address had, and takes the old marks away', () => {
    for (const [address, link] of [
      ['example.com', `https://example.com/?${MARKS}`],
      ['http://example.com/a?b=1%202&c#top', `http://example.com/a?b=1%202&c&${MARKS}#top`],
      [
        'https://example.com/?UTM_source=old&x=1&utm_id=7',
        `https://example.com/?x=1&utm_id=7&${MARKS}`,
      ],
      ['loja', null],
      ['javascript:alert(1)', null],
      ['mailto:a@example.com', null],
    ] as const) {
      expect(marked(address, utm), address).toBe(link);
    }
    expect(marked('example.com', { ...utm, term: 'a&b c' })).toContain('utm_term=a%26b%20c');
  });

  it('writes the same campaign in one way, but for what the ad fills in', () => {
    expect(tidy(' Promoção de  Natal ')).toBe('promocao-de-natal');
    expect(tidy('BR {{campaign.Name}} {Keyword}')).toBe('br-{{campaign.Name}}-{Keyword}');
    expect(marked('example.com', { ...utm, content: '{{ad.name}}' })).toContain('={{ad.name}}');
  });
});

describe('calculators', () => {
  it('gives what the numbers allow', () => {
    expect(
      resultsOf('ads', {
        spend: 500,
        impressions: 100_000,
        clicks: 1000,
        conversions: 20,
        revenue: 2000,
      }),
    ).toEqual({ cpm: 5, ctr: 0.01, cpc: 0.5, conversionRate: 0.02, cpa: 25, roas: 4, roi: 3 });
    expect(resultsOf('ads', { spend: 500, clicks: 0 })).toMatchObject({ cpc: null, roas: null });
    expect(
      resultsOf('customer', {
        investment: 1000,
        customers: 10,
        ticket: 50,
        purchases: 2,
        stay: 12,
        margin: 0.5,
      }),
    ).toEqual({ cac: 100, ltv: 600, ratio: 6, payback: 2 });
    expect(
      resultsOf('funnel', {
        target: 900,
        ticket: 100,
        closing: 0.09,
        leadRate: 0.1,
        clickCost: 0.5,
      }),
    ).toEqual({ sales: 9, leads: 100, visits: 1000, budget: 500, expectedRoas: 1.8 });
    expect(resultsOf('limit', { ticket: 200, margin: 0.25 })).toEqual({ maxCpa: 50, minRoas: 4 });
  });
});

it('makes the links and calculates as the person writes numbers', async () => {
  const user = userEvent.setup();
  renderWithProviders(<ToolsPage />);
  await user.type(screen.getByLabelText('Endereços, um por linha'), 'example.com\nloja');
  expect(screen.getByText('Não é endereço de um site: loja')).toBeInTheDocument();
  await user.type(screen.getByLabelText('Origem'), 'Google');
  await user.type(screen.getByLabelText('Mídia'), 'CPC');
  expect(screen.queryByRole('button', { name: 'Copiar link' })).not.toBeInTheDocument();
  await user.type(screen.getByLabelText('Campanha'), 'Natal');
  expect(screen.getByText(`https://example.com/?${MARKS}`)).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Copiar link' }));
  expect(await navigator.clipboard.readText()).toBe(`https://example.com/?${MARKS}`);

  await user.click(screen.getByRole('tab', { name: 'Limite por venda' }));
  await user.type(screen.getByLabelText('Valor médio da venda'), '1.200,50');
  await user.type(screen.getByLabelText('Margem (%)'), '25%');
  expect(screen.getByText('300,13')).toBeInTheDocument();
  expect(screen.getByText('4,00x')).toBeInTheDocument();
  await user.clear(screen.getByLabelText('Margem (%)'));
  await user.type(screen.getByLabelText('Margem (%)'), 'metade');
  expect(screen.getByText('Escreva um número a partir de zero.')).toBeInTheDocument();
});
