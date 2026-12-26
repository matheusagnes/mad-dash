import { screen, waitFor, within } from '@testing-library/react';
import { StrictMode } from 'react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { Route, Routes } from 'react-router';
import { beforeAll, beforeEach, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import type { Post } from '@/features/posts/api';
import { AdChangePage } from '../AdChangePage';
import { BoostPage } from '../BoostPage';
import { NewAdChangePage } from '../NewAdChangePage';
import type { AdAccount, Thing, WholeChange } from '../api';

const server = setupTestServer();
let sent: { path: string; body: unknown }[] = [];
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  sent = [];
});

const found: Thing = {
  level: 'campaign',
  id: '7',
  name: 'Verão <b>',
  campaignId: '7',
  campaignName: 'Verão <b>',
  on: false,
  state: 'PAUSED',
  daily: 50,
  left: 0,
  creativeId: '',
  creativeName: '',
};
const change: WholeChange = {
  ulid: 'C1',
  network: 'meta_ads',
  accountUlid: 'A1',
  accountName: 'Padaria',
  customer: null,
  currency: 'BRL',
  kind: 'resume',
  status: 'draft',
  found,
  creative: null,
  boost: null,
  why: '',
  error: null,
  errorReason: null,
  proposedBy: 'Ana',
  confirmedBy: null,
  confirmedAt: null,
  doneAt: null,
  createdAt: null,
  readAt: new Date().toISOString(),
  spent: 100,
  counted: 20,
  maySpend: 950,
  monthlyCap: 2000,
  digest: 'first',
  problems: [],
  canConfirm: true,
  asking: false,
};
const account: AdAccount = {
  ulid: 'A1',
  network: 'meta_ads',
  name: 'Padaria',
  currency: 'BRL',
  customer: null,
  enabled: true,
  monthlyCap: 2000,
  works: true,
};

/** The server: what it shows, and what it answers to each decision. */
function open(first: Partial<WholeChange>, answers: Record<string, () => Response> = {}) {
  let now: WholeChange = { ...change, ...first };
  server.use(
    http.get('*/api/v1/campaigns/changes/C1', () => HttpResponse.json({ data: now })),
    http.post('*/api/v1/campaigns/changes/C1/:what', async ({ params, request }) => {
      const what = String(params.what);
      sent.push({ path: what, body: await request.json().catch(() => null) });
      return answers[what]?.() ?? HttpResponse.json({ data: now });
    }),
  );
  renderWithProviders(
    // As in development, where what begins with the page begins twice.
    <StrictMode>
      <Routes>
        <Route path="/campaigns/:ulid" element={<AdChangePage />} />
      </Routes>
    </StrictMode>,
    { route: '/campaigns/C1' },
  );
  return (next: Partial<WholeChange>) => {
    now = { ...now, ...next };
  };
}
const button = (name: string | RegExp) => screen.getByRole('button', { name });
const money = (text: string) => (_: string, element: Element | null) =>
  element?.children.length === 0 && element.textContent?.replace(/\s/g, ' ') === text;

it('says the account, the money and the limit before a person confirms', async () => {
  open({});
  expect(await screen.findByRole('heading', { name: 'Religar Verão <b>' })).toBeVisible();
  expect(screen.getByText('Padaria')).toBeVisible();
  const effect = within(screen.getByRole('table'));
  expect(effect.getByText('pausada')).toBeVisible();
  expect(effect.getByText('ligada')).toBeVisible();
  expect(effect.getByText(money('R$ 50,00 por dia'))).toBeVisible();
  for (const amount of ['R$ 100,00', 'R$ 20,00', 'R$ 950,00', 'R$ 1.070,00', 'R$ 2.000,00']) {
    expect(screen.getByText(money(amount))).toBeVisible();
  }
  expect(button('Religar')).toBeDisabled();
  expect(sent).toEqual([]);
});

it('confirms exactly what was on the screen', async () => {
  const user = userEvent.setup();
  open({}, { confirm: () => HttpResponse.json({ data: { ...change, status: 'done' } }) });
  await user.click(await screen.findByRole('checkbox'));
  await user.click(button('Religar'));
  await waitFor(() => expect(sent).toEqual([{ path: 'confirm', body: { digest: 'first' } }]));
});

it('asks for another yes when the network changed meanwhile', async () => {
  const user = userEvent.setup();
  const becomes = open(
    {},
    {
      confirm: () => {
        becomes({ digest: 'second', found: { ...found, daily: 90 } });
        return HttpResponse.json(
          { error: { code: 'ad.changed', message: 'Changed.' } },
          { status: 409 },
        );
      },
    },
  );
  await user.click(await screen.findByRole('checkbox'));
  await user.click(button('Religar'));
  expect(await screen.findByText(money('R$ 90,00 por dia'))).toBeVisible();
  expect(screen.getByRole('checkbox')).not.toBeChecked();
  expect(button('Religar')).toBeDisabled();
});

it('has no way to confirm what goes over the limit, or for who may not', async () => {
  open({ problems: ['over_cap'] });
  expect(await screen.findByRole('alert')).toHaveTextContent('Passaria do teto do mês.');
  expect(screen.queryByRole('button', { name: 'Religar' })).toBeNull();
});

it('only shows it to who may not confirm', async () => {
  open({ canConfirm: false });
  expect(await screen.findByText('Só uma pessoa no estúdio confirma esta mudança.')).toBeVisible();
  expect(screen.queryByRole('checkbox')).toBeNull();
});

it('looks at the network again before an old proposal is confirmed', async () => {
  open({ readAt: '2026-01-01T00:00:00Z' });
  await waitFor(() => expect(sent.map(({ path }) => path)).toEqual(['refresh']));
  await waitFor(() => expect(button('Ler a rede de novo')).toBeEnabled());
  expect(sent).toHaveLength(1);
});

it('asks a person what became of it, and never sends it again', async () => {
  const user = userEvent.setup();
  open({ status: 'unknown', readAt: '2026-01-01T00:00:00Z' });
  expect(await screen.findByText('Não sabemos se a mudança foi feita')).toBeVisible();
  expect(screen.queryByRole('button', { name: 'Religar' })).toBeNull();
  await user.click(button('Foi feita'));
  await waitFor(() => expect(sent).toEqual([{ path: 'resolve', body: { isDone: true } }]));
});

it('proposes what an alert opened, and changes nothing by itself', async () => {
  const user = userEvent.setup();
  const asked: string[] = [];
  server.use(
    http.get('*/api/v1/campaigns/accounts', () => HttpResponse.json({ data: [account] })),
    http.get('*/api/v1/campaigns/accounts/A1/campaigns', ({ request }) => {
      asked.push(new URL(request.url).search);
      return HttpResponse.json({ data: [{ ...found, on: true }] });
    }),
    http.post('*/api/v1/campaigns/changes', async ({ request }) => {
      sent.push({ path: 'propose', body: await request.json() });
      return HttpResponse.json({ data: change }, { status: 201 });
    }),
  );
  renderWithProviders(
    <Routes>
      <Route path="/campaigns/new" element={<NewAdChangePage />} />
      <Route path="/campaigns/:ulid" element={<p>A mudança</p>} />
    </Routes>,
    { route: '/campaigns/new?account=A1' },
  );
  await user.selectOptions(await screen.findByLabelText('O que fazer'), 'pause');
  await waitFor(() => expect(screen.getByLabelText('Campanha')).toBeEnabled());
  await user.selectOptions(screen.getByLabelText('Campanha'), '7');
  expect(sent).toEqual([]);
  await user.click(button('Ver o efeito'));
  expect(await screen.findByText('A mudança')).toBeVisible();
  expect(sent).toEqual([
    {
      path: 'propose',
      body: { accountUlid: 'A1', kind: 'pause', level: 'campaign', id: '7', creativeId: null },
    },
  ]);
  expect(asked).toEqual(['', '?campaign=7']);
});

it('says who sees a post and for how much before it is boosted', async () => {
  open({
    kind: 'boost',
    maySpend: 300,
    boost: {
      network: 'instagram',
      name: '@padaria',
      text: 'Pão <b>fresco</b>',
      url: 'javascript:alert(1)',
      amount: 300,
      days: 5,
      countries: ['BR', 'PT'],
      ageMin: 25,
      ageMax: 65,
    },
  });
  expect(await screen.findByText('@padaria (Instagram)')).toBeVisible();
  expect(screen.getByText('Brasil, Portugal · 25 a 65+ anos')).toBeVisible();
  expect(screen.getByText('5 dias, a partir da confirmação')).toBeVisible();
  expect(screen.getByText(money('até R$ 300,00, em 5 dias'))).toBeVisible();
  expect(screen.getByText(/^O valor é para todos os dias juntos/)).toBeVisible();
  expect(screen.getByText('Pão <b>fresco</b>')).toBeVisible();
  expect(screen.queryByRole('link', { name: 'Ver na rede' })).toBeNull();
  expect(button('Impulsionar o post')).toBeDisabled();
});

it('only offers the ad accounts of the customer of the post', async () => {
  const user = userEvent.setup();
  const kilo = { ulid: 'K', name: 'Kilo' };
  const post = {
    ulid: 'P1',
    text: 'Pão',
    customer: kilo,
    places: [
      {
        ulid: 'T1',
        network: 'facebook',
        profileName: 'Padaria',
        kind: 'feed',
        status: 'published',
        sentText: null,
      },
    ],
  } as unknown as Post;
  server.use(
    http.get('*/api/v1/posts/P1', () => HttpResponse.json({ data: post })),
    http.get('*/api/v1/campaigns/accounts', () =>
      HttpResponse.json({
        data: [
          account,
          { ...account, ulid: 'A2', name: 'Kilo Ads', customer: kilo },
          { ...account, ulid: 'A3', name: 'Off', customer: kilo, enabled: false },
        ],
      }),
    ),
    http.post('*/api/v1/campaigns/boosts', async ({ request }) => {
      sent.push({ path: 'boost', body: await request.json() });
      return HttpResponse.json({ data: change }, { status: 201 });
    }),
  );
  renderWithProviders(
    <Routes>
      <Route path="/posts/:ulid/boost/:place" element={<BoostPage />} />
      <Route path="/campaigns/:ulid" element={<p>A mudança</p>} />
    </Routes>,
    { route: '/posts/P1/boost/T1' },
  );
  const accounts = await screen.findByLabelText('Conta de anúncio');
  expect(
    within(accounts)
      .getAllByRole('option')
      .map((one) => one.textContent),
  ).toEqual(['Escolha…', 'Kilo Ads']);
  await user.type(screen.getByLabelText('Valor total (BRL)'), '300');
  expect(button('Ver o efeito')).toBeDisabled();
  await user.selectOptions(screen.getByLabelText('Países'), 'BR');
  await user.click(button('Ver o efeito'));
  expect(await screen.findByText('A mudança')).toBeVisible();
  expect(sent).toEqual([
    {
      path: 'boost',
      body: {
        accountUlid: 'A2',
        place: 'T1',
        amount: 300,
        days: 7,
        countries: ['BR'],
        ageMin: 18,
        ageMax: 65,
      },
    },
  ]);
});
