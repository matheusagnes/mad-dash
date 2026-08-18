// Interactions accordion: the radio-cards write display.drill on the builder
// draft (Tier B — store-level effects are covered in builder-store.test.ts).
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it } from 'vitest';
import '@/app/i18n';
import i18n from '@/app/i18n';
import { useBuilderStore } from '../../builder-store';
import { InteractionsSection } from './InteractionsSection';

beforeEach(async () => {
  await i18n.changeLanguage('en');
  useBuilderStore.getState().init({ kind: 'model', datasetUlid: 'dst_1' });
});

describe('InteractionsSection', () => {
  it('enables filter mode via the radio-card and turns it off again', async () => {
    const user = userEvent.setup();
    render(<InteractionsSection kind="model" dimensionRefs={['country']} />);

    expect(screen.getByRole('radio', { name: /off/i })).toHaveAttribute('aria-checked', 'true');

    await user.click(screen.getByRole('radio', { name: /filter this dashboard/i }));
    expect(useBuilderStore.getState().draft.display.drill).toEqual({
      enabled: true,
      mode: 'filter',
    });

    await user.click(screen.getByRole('radio', { name: /off/i }));
    expect(useBuilderStore.getState().draft.display.drill).toBeUndefined();
  });

  it('previews the emitted dimension keys in natural language', () => {
    render(<InteractionsSection kind="model" dimensionRefs={['country', 'status']} />);
    expect(
      screen.getByText('Clicking a data point filters the dashboard by country, status.'),
    ).toBeInTheDocument();
  });

  it('disables everything but Off while the widget has no dimensions', () => {
    render(<InteractionsSection kind="model" dimensionRefs={[]} />);
    expect(screen.getByText('Add at least one dimension to enable drill-down.')).toBeInTheDocument();
    expect(screen.getByRole('radio', { name: /filter this dashboard/i })).toBeDisabled();
  });
});
