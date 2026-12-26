// EmbedFilterBar (jsdom): locked defs render as read-only chips (no control),
// unlocked selects with ≤3 options render segmented and apply through the
// store, and locked values never become editable.
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it } from 'vitest';
import { I18nextProvider } from 'react-i18next';
import { embedI18n } from '../i18n';
import { useEmbedStore } from '../store';
import type { EmbedDashboard, EmbedFilterDef } from '../types';
import { EmbedFilterBar } from './EmbedFilterBar';

const defs: EmbedFilterDef[] = [
  {
    key: 'region',
    label: 'Region',
    type: 'select',
    options: [
      { value: 'sul', label: 'Sul' },
      { value: 'norte', label: 'Norte' },
    ],
  },
  {
    key: 'uf',
    label: 'UF',
    type: 'select',
    locked: true,
    default: 'RS',
    options: [{ value: 'RS', label: 'Rio Grande do Sul' }],
  },
];

const dashboard: EmbedDashboard = { name: 'Dash', layout: [], filters: defs, widgets: [] };

function showing(filters: EmbedFilterDef[]) {
  useEmbedStore.setState({ dashboard: { ...dashboard, filters } });
}

function renderBar() {
  return render(
    <I18nextProvider i18n={embedI18n}>
      <EmbedFilterBar doc={{ tabs: [], items: [] }} />
    </I18nextProvider>,
  );
}

beforeEach(async () => {
  await embedI18n.changeLanguage('en');
  useEmbedStore.setState({ dashboard, filterValues: {}, cells: {} });
});

describe('EmbedFilterBar', () => {
  it('renders a locked def as a read-only chip (no control, resolved label)', () => {
    renderBar();
    // The chip shows the def label + the option label of the pinned value…
    expect(screen.getByText('UF')).toBeInTheDocument();
    expect(screen.getByText('Rio Grande do Sul')).toBeInTheDocument();
    // …and offers NO control for it: no group/select/input labelled UF.
    expect(screen.queryByRole('group', { name: 'UF' })).not.toBeInTheDocument();
    expect(screen.queryByRole('combobox', { name: 'UF' })).not.toBeInTheDocument();
    // The only interactive elements belong to the unlocked segmented control.
    for (const btn of screen.getAllByRole('button')) {
      expect(btn.textContent).not.toContain('Rio Grande do Sul');
    }
  });

  it('applies an unlocked segmented option through the store', async () => {
    const user = userEvent.setup();
    renderBar();
    const group = screen.getByRole('group', { name: 'Region' });
    expect(group).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Sul' }));
    expect(useEmbedStore.getState().filterValues).toEqual({ region: 'sul' });
  });

  it('locked defs stay inert even if forced through the store API', () => {
    renderBar();
    useEmbedStore.getState().applyFilters({ uf: 'SP' });
    expect(useEmbedStore.getState().filterValues).toEqual({});
  });

  it('shows the clear action only when dirty and clears through the store', async () => {
    const user = userEvent.setup();
    renderBar();
    expect(screen.queryByRole('button', { name: /clear filters/i })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Norte' }));
    await user.click(screen.getByRole('button', { name: /clear filters/i }));
    expect(useEmbedStore.getState().filterValues).toEqual({});
  });
});

it('describes differing fixed destinations without inventing one shared value', () => {
  showing([{ key: 'country', label: 'Country', type: 'text', locked: true, fixedPerWidget: true }]);
  render(
    <I18nextProvider i18n={embedI18n}>
      <EmbedFilterBar doc={{ tabs: [], items: [] }} />
    </I18nextProvider>,
  );
  expect(screen.getByText('Defined per chart')).toBeInTheDocument();
  expect(screen.queryByRole('textbox', { name: 'Country' })).not.toBeInTheDocument();
});

it('says a locked period in words', () => {
  const when: EmbedFilterDef = {
    key: 'when',
    label: 'When',
    type: 'date_range',
    locked: true,
    default: 'last-30-days',
  };
  showing([when]);
  render(
    <I18nextProvider i18n={embedI18n}>
      <EmbedFilterBar doc={{ tabs: [], items: [] }} />
    </I18nextProvider>,
  );
  expect(screen.getByText('Last 30 days')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /When/ })).not.toBeInTheDocument();
});
