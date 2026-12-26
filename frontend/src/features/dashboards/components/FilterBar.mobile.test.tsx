// Phone-width behaviour of the filter bar: a summary row that says how many
// filters are active, and a bottom sheet with the same controls. The desktop
// markup stays in FilterBar.test.tsx — this file only covers what a narrow
// screen adds.
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { useEditorStore } from '../editor-store';
import type { DashboardFilterDef } from '../types';
import { FilterBar } from './FilterBar';

const defs: DashboardFilterDef[] = [
  { key: 'q', label: 'Cliente', type: 'text' },
  {
    key: 'country',
    label: 'País',
    type: 'select',
    options: [
      { value: 'BR', label: 'BR' },
      { value: 'US', label: 'US' },
    ],
  },
];

const openSheet = async (user: ReturnType<typeof userEvent.setup>) => {
  await user.click(screen.getByRole('button', { name: /Filtros/ }));
  return screen.getByRole('dialog');
};

// jsdom's navigator says en-US; the assertions below read the pt-BR copy the
// product ships by default.
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  useEditorStore.setState({ filterValues: {} });
});

describe('FilterBar — phone sheet', () => {
  it('offers a summary row that opens the sheet', async () => {
    const user = userEvent.setup();
    render(<FilterBar dashUlid="d1" defs={defs} />);

    const trigger = screen.getByRole('button', { name: /Filtros/ });
    expect(trigger).toHaveAttribute('aria-haspopup', 'dialog');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();

    const sheet = await openSheet(user);
    expect(within(sheet).getByText('Cliente')).toBeInTheDocument();
    expect(within(sheet).getByText('País')).toBeInTheDocument();
  });

  it('counts the active filters in the summary', async () => {
    render(<FilterBar dashUlid="d1" defs={defs} />);

    expect(screen.queryByText(/filtro/)).not.toBeInTheDocument();

    useEditorStore.setState({ filterValues: { country: 'BR' } });
    expect(await screen.findByText('1 filtro ativo')).toBeInTheDocument();

    useEditorStore.setState({ filterValues: { country: 'BR', q: 'acme' } });
    expect(await screen.findByText('2 filtros ativos')).toBeInTheDocument();
  });

  it('applies a value picked inside the sheet', async () => {
    const user = userEvent.setup();
    render(<FilterBar dashUlid="d1" defs={defs} />);

    const sheet = await openSheet(user);
    await user.click(within(sheet).getByRole('button', { name: 'US' }));

    expect(useEditorStore.getState().filterValues).toEqual({ country: 'US' });
  });

  it('closes on "Pronto" without touching the applied values', async () => {
    const user = userEvent.setup();
    useEditorStore.setState({ filterValues: { country: 'BR' } });
    render(<FilterBar dashUlid="d1" defs={defs} />);

    const sheet = await openSheet(user);
    await user.click(within(sheet).getByRole('button', { name: 'Pronto' }));

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(useEditorStore.getState().filterValues).toEqual({ country: 'BR' });
  });

  it('clears every filter from inside the sheet', async () => {
    const user = userEvent.setup();
    useEditorStore.setState({ filterValues: { country: 'BR' } });
    render(<FilterBar dashUlid="d1" defs={defs} />);

    const sheet = await openSheet(user);
    await user.click(within(sheet).getByRole('button', { name: /Voltar ao padrão/ }));

    expect(useEditorStore.getState().filterValues).toEqual({});
  });
});
