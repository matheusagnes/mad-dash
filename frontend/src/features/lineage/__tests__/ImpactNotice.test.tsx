/**
 * The impact warning that rides inside the existing delete confirmations.
 *
 * Two behaviours matter as much as the copy: it must add NOTHING to a
 * confirmation for an unused object, and it must not fire a request until the
 * dialog it lives in is actually open.
 */
import { screen, waitFor } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { ImpactNotice } from '../components/ImpactNotice';
import type { LineageImpact } from '../types';
import { DASH_ULID, DATASET_ULID, renderWithProviders, WIDGET_ULID } from './test-utils';

const server = setupTestServer();
const IMPACT = '*/api/v1/lineage/impact';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

function makeImpact(overrides: Partial<LineageImpact> = {}): LineageImpact {
  return {
    node: {
      id: `dataset:${DATASET_ULID}`,
      type: 'dataset',
      ulid: DATASET_ULID,
      name: 'Vendas',
      href: null,
      meta: {},
    },
    total: 4,
    groups: [
      {
        type: 'widget',
        count: 2,
        items: [
          {
            id: `widget:${WIDGET_ULID}`,
            type: 'widget',
            ulid: WIDGET_ULID,
            name: 'Receita por país',
            href: `/widgets/${WIDGET_ULID}/edit`,
            meta: {},
          },
        ],
        truncated: true,
      },
      {
        type: 'subscription',
        count: 1,
        items: [
          {
            id: 'subscription:01J0000000000000000000SUB1',
            type: 'subscription',
            ulid: '01J0000000000000000000SUB1',
            name: 'weekly',
            href: `/dashboards/${DASH_ULID}`,
            meta: {},
          },
        ],
        truncated: false,
      },
    ],
    truncated: false,
    ...overrides,
  };
}

function serve(payload: LineageImpact) {
  server.use(http.get(IMPACT, () => HttpResponse.json({ data: payload })));
}

describe('ImpactNotice', () => {
  it('states the total and names what breaks, with links', async () => {
    serve(makeImpact());

    renderWithProviders(<ImpactNotice type="dataset" ulid={DATASET_ULID} />);

    expect(await screen.findByRole('alert')).toHaveTextContent('4 objetos dependem disto');
    expect(screen.getByRole('link', { name: 'Receita por país' })).toHaveAttribute(
      'href',
      `/widgets/${WIDGET_ULID}/edit`,
    );
    expect(screen.getByText('Assinatura')).toBeInTheDocument();
  });

  it('shows the overflow count for a group it could not list in full', async () => {
    serve(makeImpact());

    renderWithProviders(<ImpactNotice type="dataset" ulid={DATASET_ULID} />);

    await screen.findByRole('alert');
    expect(screen.getByText(/\+1/)).toBeInTheDocument();
  });

  it('renders nothing when nothing depends on the object', async () => {
    serve(makeImpact({ total: 0, groups: [] }));

    const { container } = renderWithProviders(<ImpactNotice type="dataset" ulid={DATASET_ULID} />);

    await waitFor(() => expect(container).toBeEmptyDOMElement());
  });

  it('does not call the API while its dialog is closed', async () => {
    let calls = 0;
    server.use(
      http.get(IMPACT, () => {
        calls += 1;
        return HttpResponse.json({ data: makeImpact() });
      }),
    );

    renderWithProviders(<ImpactNotice type="dataset" ulid={DATASET_ULID} open={false} />);

    await waitFor(() => expect(calls).toBe(0));
    expect(screen.queryByTestId('impact-notice')).not.toBeInTheDocument();
  });
});
