// DrillBreadcrumbs: chips mirror the drill stack; removing one clears its
// filter, "All" clears every drill filter. Hidden with an empty stack.
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it } from 'vitest';
import '@/app/i18n';
import i18n from '@/app/i18n';
import { useEditorStore } from '../editor-store';
import { DrillBreadcrumbs } from './DrillBreadcrumbs';

beforeEach(async () => {
  await i18n.changeLanguage('en');
  useEditorStore.setState({ filterValues: {}, drillStack: [] });
});

describe('DrillBreadcrumbs', () => {
  it('renders nothing while no drill is active', () => {
    const { container } = render(<DrillBreadcrumbs />);
    expect(container).toBeEmptyDOMElement();
  });

  it('shows one chip per drill entry with label and value', () => {
    useEditorStore.getState().pushDrill([
      { key: 'country', value: 'BR', label: 'Country' },
      { key: 'status', value: 'paid' },
    ]);
    render(<DrillBreadcrumbs />);

    expect(screen.getByText('All')).toBeInTheDocument();
    expect(screen.getByText('Country:')).toBeInTheDocument();
    expect(screen.getByText('BR')).toBeInTheDocument();
    expect(screen.getByText('status:')).toBeInTheDocument(); // no label → key
    expect(screen.getByText('paid')).toBeInTheDocument();
  });

  it('chip ✕ clears exactly that filter', async () => {
    const user = userEvent.setup();
    useEditorStore.getState().pushDrill([
      { key: 'country', value: 'BR', label: 'Country' },
      { key: 'status', value: 'paid' },
    ]);
    render(<DrillBreadcrumbs />);

    await user.click(screen.getByRole('button', { name: 'Remove Country filter' }));

    const s = useEditorStore.getState();
    expect(s.drillStack.map((c) => c.key)).toEqual(['status']);
    expect(s.filterValues).toEqual({ country: '', status: 'paid' });
    expect(screen.queryByText('BR')).not.toBeInTheDocument();
  });

  it('"All" clears the whole trail', async () => {
    const user = userEvent.setup();
    useEditorStore.getState().pushDrill([{ key: 'country', value: 'BR' }]);
    const { container } = render(<DrillBreadcrumbs />);

    await user.click(screen.getByText('All'));

    expect(useEditorStore.getState().drillStack).toEqual([]);
    expect(useEditorStore.getState().filterValues).toEqual({ country: '' });
    expect(container).toBeEmptyDOMElement();
  });
});
