import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it } from 'vitest';
import '@/app/i18n';
import { useEditorStore } from '../editor-store';
import type { DashboardFilterDef } from '../types';
import { FilterBar } from './FilterBar';

const selectDef = (options: string[]): DashboardFilterDef => ({
  key: 'country',
  label: 'Country',
  type: 'select',
  options: options.map((value) => ({ value, label: value })),
});

const searchDef: DashboardFilterDef = { key: 'q', label: 'Search name', type: 'text' };

beforeEach(() => {
  useEditorStore.setState({ filterValues: {} });
});

describe('FilterBar', () => {
  it('renders nothing without defs', () => {
    const { container } = render(<FilterBar dashUlid="d1" defs={[]} />);
    expect(container).toBeEmptyDOMElement();
  });

  it('renders a segmented control for selects with ≤3 options', async () => {
    const user = userEvent.setup();
    render(<FilterBar dashUlid="d1" defs={[selectDef(['BR', 'US', 'AR'])]} />);

    const group = screen.getByRole('group', { name: 'Country' });
    const buttons = group.querySelectorAll('button');
    expect(buttons).toHaveLength(4); // "All" + 3 options
    expect(screen.queryByRole('combobox')).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'US' }));
    expect(useEditorStore.getState().filterValues).toEqual({ country: 'US' });
  });

  it('renders a select for more than 3 options', () => {
    render(<FilterBar dashUlid="d1" defs={[selectDef(['BR', 'US', 'AR', 'CL'])]} />);
    expect(screen.getByRole('combobox', { name: 'Country' })).toBeInTheDocument();
    expect(screen.queryByRole('group', { name: 'Country' })).not.toBeInTheDocument();
  });

  it('applies a search filter on Enter only', async () => {
    const user = userEvent.setup();
    render(<FilterBar dashUlid="d1" defs={[searchDef]} />);

    const input = screen.getByRole('textbox', { name: 'Search name' });
    await user.type(input, 'acme');
    // typing alone must not apply
    expect(useEditorStore.getState().filterValues).toEqual({});

    await user.type(input, '{Enter}');
    expect(useEditorStore.getState().filterValues).toEqual({ q: 'acme' });
  });

  it('clear resets applied values', async () => {
    const user = userEvent.setup();
    useEditorStore.setState({ filterValues: { q: 'acme' } });
    render(<FilterBar dashUlid="d1" defs={[searchDef]} />);

    // the clear affordance only shows when something is applied
    const buttons = screen.getAllByRole('button');
    await user.click(buttons[buttons.length - 1]);
    expect(useEditorStore.getState().filterValues).toEqual({});
  });

  it('puts filters under the name of their group, and takes several codes at once', async () => {
    const user = userEvent.setup();
    const ids: DashboardFilterDef = {
      ...searchDef,
      type: 'id',
      multiple: true,
      group: 'Orders',
    };
    render(<FilterBar dashUlid="d1" defs={[selectDef(['BR']), ids]} />);
    const group = screen.getByRole('group', { name: 'Orders' });
    const input = within(group).getByRole('textbox', { name: 'Search name' });
    await user.type(input, '10 11;10{Enter}');
    expect(useEditorStore.getState().filterValues).toEqual({ q: '10,11' });
  });

  it('stays behind a button, with the filters of the cards out of it', () => {
    useEditorStore.setState({ filterValues: { q: 'acme' } });
    const country = selectDef(['BR']);
    render(
      <FilterBar dashUlid="d1" defs={[country, searchDef]} shown={[searchDef]} place="side" />,
    );
    expect(document.querySelector('.mdf-open')).toHaveTextContent('1');
    const drawer = within(document.querySelector<HTMLElement>('dialog')!);
    expect(drawer.getByRole('textbox', { name: 'Search name', hidden: true })).toHaveValue('acme');
    expect(drawer.queryByRole('group', { name: 'Country', hidden: true })).toBeNull();
  });
});
