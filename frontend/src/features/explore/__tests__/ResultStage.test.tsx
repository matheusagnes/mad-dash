import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { ResultStage } from '../components/ResultStage';
import type { ExplorePreview } from '../queries';

beforeAll(async () => {
  await i18n.changeLanguage('en');
});
const preview: ExplorePreview = {
  status: 'success',
  key: 'country',
  error: null,
  refresh: vi.fn(),
  data: {
    block: {
      type: 'table',
      title: 'Revenue',
      columns: [{ key: 'country', label: 'Country' }],
      rows: [{ country: 'BR' }],
      k: [{ country: 'BR' }],
    },
    columns: [],
    meta: {
      rowCount: 1,
      truncated: false,
      execMs: 1,
      cache: 'miss',
      generatedAt: '2026-09-09T12:00:00Z',
      warnings: [],
    },
  },
};

it('focuses result actions, keeps focus through refresh and restores it on Escape or after choosing detail', async () => {
  const user = userEvent.setup();
  const detail = vi.fn();
  const filter = vi.fn();
  const props = { catalog: [], runnable: true, joins: false, onFilterBy: filter, onDetail: detail };
  const view = render(<ResultStage preview={preview} {...props} />);
  const source = screen.getByRole('button', { name: /^Explore data:/ });
  source.focus();
  await user.keyboard('{Enter}');
  expect(screen.getByRole('button', { name: 'Filter by this' })).toHaveFocus();
  await user.tab();
  expect(screen.getByRole('button', { name: 'See detail' })).toHaveFocus();
  view.rerender(<ResultStage preview={{ ...preview, status: 'loading' }} {...props} />);
  expect(screen.getByRole('button', { name: 'See detail' })).toHaveFocus();
  await user.keyboard('{Escape}');
  expect(source).toHaveFocus();
  expect(detail).not.toHaveBeenCalled();
  await user.keyboard(' ');
  await user.tab();
  await user.keyboard('{Enter}');
  expect(detail).toHaveBeenCalledExactlyOnceWith({ country: 'BR' });
  expect(view.container.querySelector('.md-blocks')).toHaveFocus();
  expect(screen.queryByRole('button', { name: 'See detail' })).toBeNull();
});

it('says when a join repeated rows, and whether that changed a number', () => {
  const of = (meta: object) => ({
    ...preview,
    data: { ...preview.data!, meta: { ...preview.data!.meta, ...meta } },
  });
  const stage = (meta: object, joins = true) => (
    <ResultStage
      preview={of(meta)}
      catalog={[]}
      runnable
      joins={joins}
      onFilterBy={vi.fn()}
      onDetail={vi.fn()}
    />
  );
  const { rerender } = render(stage({ fanoutSafe: true, dedupedAliases: [] }));
  expect(screen.queryByRole('status')).toBeNull();
  rerender(stage({ fanoutSafe: true, dedupedAliases: ['Customers'] }));
  expect(screen.getByRole('status')).toHaveTextContent('counted once');
  rerender(stage({ fanoutSafe: false, dedupedAliases: [] }));
  expect(screen.getByRole('status')).toHaveTextContent('more than once');
  rerender(stage({ fanoutSafe: false }, false));
  expect(screen.queryByRole('status')).toBeNull();
});
