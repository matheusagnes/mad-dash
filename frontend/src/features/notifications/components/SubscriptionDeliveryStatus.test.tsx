import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '../__tests__/test-utils';
import type { SubscriptionDelivery } from '../types';
import { SubscriptionDeliveryStatus } from './SubscriptionDeliveryStatus';

beforeAll(async () => {
  await i18n.changeLanguage('en');
});
const state: SubscriptionDelivery = {
  status: 'accepted',
  startedAt: '2026-09-09T12:00:00Z',
  finishedAt: '2026-09-09T12:01:00Z',
};

describe('subscription delivery status', () => {
  it('distinguishes a partial report from destination acceptance', async () => {
    renderWithProviders(
      <SubscriptionDeliveryStatus
        dashboardUlid="sales"
        delivery={{
          ...state,
          status: 'partial',
          reason: 'content',
          renderedWidgets: 1,
          unavailableWidgets: 2,
          omittedWidgets: 3,
          attachmentWarnings: 1,
          accepted: 1,
          failed: 0,
          skipped: 0,
          version: 4,
        }}
      />,
    );
    expect(screen.getByText('Partial sending or report')).toBeVisible();
    await userEvent.click(screen.getByText('View details'));
    expect(screen.getByText('Dashboard version: 4.')).toBeVisible();
    expect(
      screen.getByText('Analyses. Generated: 1. Unavailable: 2. Beyond the report limit: 3.'),
    ).toBeVisible();
    expect(screen.getByText('Targets. Accepted: 1. Failed: 0. Skipped: 0.')).toBeVisible();
    expect(screen.getByText(/Attachment generation warnings: 1/)).toBeVisible();
    expect(screen.getByText(/does not confirm inbox delivery/)).toBeVisible();
    expect(screen.getByRole('link', { name: 'Review dashboard' })).toHaveAttribute(
      'href',
      '/dashboards/sales/edit',
    );
  });

  it('reports interrupted mail without inventing zero accepted recipients', async () => {
    renderWithProviders(
      <SubscriptionDeliveryStatus
        dashboardUlid="sales"
        delivery={{ ...state, status: 'failed', reason: 'transport' }}
      />,
    );
    await userEvent.click(screen.getByText('View details'));
    expect(screen.getByText(/Some recipients may already have received/)).toBeVisible();
    expect(screen.queryByText(/Targets:/)).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Review delivery channels' })).toHaveAttribute(
      'href',
      '/settings/delivery',
    );
  });

  it('distinguishes channel failure from delivery completion and zero accepted targets', async () => {
    renderWithProviders(
      <SubscriptionDeliveryStatus
        dashboardUlid="sales"
        delivery={{
          ...state,
          status: 'failed',
          reason: 'transport',
          accepted: 0,
          failed: 2,
          skipped: 0,
        }}
      />,
    );
    expect(screen.getByText('Delivery attempt failed')).toBeVisible();
    await userEvent.click(screen.getByText('View details'));
    expect(screen.getByText('Targets. Accepted: 0. Failed: 2. Skipped: 0.')).toBeVisible();
    expect(screen.queryByText(/Some recipients may already have received/)).not.toBeInTheDocument();
    expect(screen.queryByText(/does not confirm inbox delivery/)).not.toBeInTheDocument();
  });

  it('does not present a start without completion as a currently running worker', async () => {
    renderWithProviders(
      <SubscriptionDeliveryStatus
        dashboardUlid="sales"
        delivery={{ ...state, status: 'started', finishedAt: null }}
      />,
    );
    expect(screen.getByText('Attempt started, completion not recorded')).toBeVisible();
    await userEvent.click(screen.getByText('View details'));
    expect(screen.getByText(/does not confirm that the process is still running/)).toBeVisible();
  });
});
