import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { ModeFields } from '../components/ModeFields';
import { PaceFields } from '../components/PaceFields';
import { draftOf, wishOf, type Draft } from '../lib/draft';
import type { Pace } from '../types';
import { makeOffer } from './fixtures';

beforeAll(() => i18n.changeLanguage('en'));

function Choosing({ seen }: { seen: (draft: Draft) => void }) {
  const [draft, setDraft] = useState(() =>
    draftOf(
      makeOffer('sales', {
        key: [],
        keyChoices: ['id', 'email', 'updated_at'],
        charge: { bytes: 3 * 1024 ** 3, most: 20 * 1024 ** 3 },
      }),
    ),
  );
  seen(draft);
  return <ModeFields id="mode" draft={draft} table={undefined} onChange={setDraft} />;
}

describe('a database that enforces no key and charges for what is read', () => {
  it('copies what changed once a key is chosen, and whole without one', async () => {
    const user = userEvent.setup();
    const seen = vi.fn();
    render(<Choosing seen={seen} />);
    const only = screen.getByRole('checkbox', { name: 'Copy only what changed' });
    expect(only).toBeDisabled();
    expect(screen.getByText(/reads about 3 GB/)).toBeInTheDocument();

    const key = screen.getByRole('combobox', { name: 'What tells one row from another' });
    // The e-mail is not copied, so no row can be told by it.
    expect(within(key).queryByRole('option', { name: 'email' })).not.toBeInTheDocument();
    await user.selectOptions(key, 'id');
    await user.click(only);
    expect(wishOf(seen.mock.lastCall?.[0] as Draft, null)).toMatchObject({
      key: ['id'],
      mode: 'changed',
      changedColumn: 'updated_at',
    });

    await user.click(screen.getByRole('button', { name: 'Take id out' }));
    expect(wishOf(seen.mock.lastCall?.[0] as Draft, null)).toMatchObject({
      key: [],
      mode: 'whole',
    });
  });

  it('limits what a copy may read only where that is charged', async () => {
    const user = userEvent.setup();
    const change = vi.fn();
    const pace: Pace = { rowsPerSecond: 0, maxBytes: 0, hours: null };
    const { unmount } = render(
      <PaceFields value={pace} timezone="UTC" charges={false} onChange={change} />,
    );
    expect(screen.queryByLabelText('The most that one copy may read')).not.toBeInTheDocument();
    unmount();
    render(<PaceFields value={pace} timezone="UTC" charges onChange={change} />);
    await user.selectOptions(screen.getByLabelText('The most that one copy may read'), '10 GB');
    expect(change).toHaveBeenCalledWith({ ...pace, maxBytes: 10 * 1024 ** 3 });
  });
});
