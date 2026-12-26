import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import '@/app/i18n';
import { PictureCard } from './PictureCard';

const load = () => Promise.resolve(new Blob(['x'], { type: 'image/png' }));

beforeEach(() => {
  URL.createObjectURL = vi.fn(() => 'blob:one');
  URL.revokeObjectURL = vi.fn();
});

describe('PictureCard', () => {
  it('shows the picture with its text, and lets the file go', async () => {
    const { unmount } = render(<PictureCard picture="a" text="The shop" load={load} />);
    expect(await screen.findByRole('img', { name: 'The shop' })).toHaveAttribute('src', 'blob:one');
    expect(screen.queryByRole('link')).toBeNull();
    unmount();
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:one');
  });

  it('leads only to a safe address, in another tab', async () => {
    const { rerender } = render(
      <PictureCard picture="a" text="The shop" load={load} url="https://shop.example" />,
    );
    const link = await screen.findByRole('link');
    expect(link).toHaveAttribute('rel', 'noopener noreferrer');
    rerender(<PictureCard picture="a" text="The shop" load={load} url="javascript:alert(1)" />);
    expect(screen.queryByRole('link')).toBeNull();
  });

  it('opens another dashboard without leaving the page', async () => {
    const open = vi.fn();
    render(
      <PictureCard picture="a" text="" load={load} inside={{ href: '/dashboards/b', open }} />,
    );
    await userEvent.click(await screen.findByRole('link'));
    expect(open).toHaveBeenCalledOnce();
  });

  it('says the text when the file does not come', async () => {
    const none = () => Promise.reject(new Error('404'));
    render(<PictureCard picture="a" text="The shop" load={none} />);
    expect(await screen.findByText('The shop')).toBeVisible();
    expect(screen.queryByRole('img')).toBeNull();
  });
});
