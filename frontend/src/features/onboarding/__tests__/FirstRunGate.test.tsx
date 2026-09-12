/**
 * The gate that greets a brand-new member — and the one thing it must never
 * do is greet anyone twice, or interrupt someone who arrived with a purpose.
 */
import { screen, waitFor } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { setupTestServer } from '@/test/msw';
import { FirstRunGate } from '../components/FirstRunGate';
import { makeSnapshot, renderWithProviders } from './test-utils';
import type { OnboardingSnapshot } from '../types';

let snapshot: OnboardingSnapshot;
const reads = vi.fn();

setupTestServer(
  http.get('*/api/v1/onboarding', () => {
    reads();
    return HttpResponse.json({ data: snapshot });
  }),
);

beforeEach(() => {
  snapshot = makeSnapshot();
  reads.mockClear();
});

const path = () => screen.getByTestId('path').textContent;

describe('FirstRunGate', () => {
  it('guides a new member who lands on the dedicated home', async () => {
    renderWithProviders(<FirstRunGate />, { route: '/home' });
    await waitFor(() => expect(path()).toBe('/primeiros-passos'));
  });
  it('sends a fresh member from the landing route to the setup flow', async () => {
    renderWithProviders(<FirstRunGate />, { route: '/dashboards' });

    await waitFor(() => expect(path()).toBe('/primeiros-passos'));
  });

  it('also catches the bare root', async () => {
    renderWithProviders(<FirstRunGate />, { route: '/' });

    await waitFor(() => expect(path()).toBe('/primeiros-passos'));
  });

  it('never hijacks a deep link someone shared', async () => {
    renderWithProviders(<FirstRunGate />, { route: '/dashboards/01J0DASH00000000000000DASH' });

    await waitFor(() => expect(reads).toHaveBeenCalled());
    expect(path()).toBe('/dashboards/01J0DASH00000000000000DASH');
  });

  it('stays out of the way once the flow has been opened', async () => {
    snapshot = makeSnapshot({ startedAt: '2026-08-18T09:00:00Z', shouldPrompt: false });
    renderWithProviders(<FirstRunGate />, { route: '/dashboards' });

    await waitFor(() => expect(reads).toHaveBeenCalled());
    expect(path()).toBe('/dashboards');
  });

  it('stays out of the way after a skip', async () => {
    snapshot = makeSnapshot({ skippedAt: '2026-08-18T09:00:00Z', shouldPrompt: false });
    renderWithProviders(<FirstRunGate />, { route: '/dashboards' });

    await waitFor(() => expect(reads).toHaveBeenCalled());
    expect(path()).toBe('/dashboards');
  });

  it('never greets a new member of an established workspace with a wizard', async () => {
    // Server-side rule, mirrored here: an organization that already has
    // dashboards does not want a setup checklist in anyone's face.
    snapshot = makeSnapshot({
      shouldPrompt: false,
      facts: { ...makeSnapshot().facts, hasDataSource: true, hasDashboard: true },
      done: { connect: true, dashboard: true, invite: false },
    });
    renderWithProviders(<FirstRunGate />, { route: '/dashboards' });

    await waitFor(() => expect(reads).toHaveBeenCalled());
    expect(path()).toBe('/dashboards');
  });

  it('renders no chrome of its own', () => {
    const { container } = renderWithProviders(<FirstRunGate />, { route: '/lixeira' });
    // Only the location probe the harness mounts.
    expect(container.querySelectorAll('[data-testid="path"]')).toHaveLength(1);
  });
});
