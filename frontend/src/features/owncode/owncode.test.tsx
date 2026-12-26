import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { api } from '@/lib/http';
import { OwnCodeDialog } from './OwnCodeDialog';
import { OwnCodePanel } from './OwnCodePanel';
import { OwnCodeSign } from './OwnCodeSign';

const wrapped = (node: ReactNode) =>
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      {node}
    </QueryClientProvider>,
  );

const dialog = (enabled: boolean, onSave = vi.fn(), code = '<b>from an agent</b>') => {
  vi.spyOn(api, 'get').mockResolvedValue({ enabled });
  wrapped(
    <OwnCodeDialog
      title="Mine"
      code={code}
      example=""
      state={{ columns: [], rows: [] }}
      onSave={onSave}
      onClose={vi.fn()}
    />,
  );
  return onSave;
};

afterEach(() => vi.restoreAllMocks());

it('runs nothing before a person asks, and allows what is saved', async () => {
  await i18n.changeLanguage('en');
  const post = vi.spyOn(api, 'post').mockResolvedValue({ enabled: true, allowed: false });
  const onSave = dialog(true);
  expect(await screen.findByText('This code is waiting for a person to allow it')).toBeVisible();
  expect(document.querySelector('iframe')).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'Try it' }));
  expect(document.querySelector('iframe')).not.toBeNull();
  fireEvent.change(screen.getByLabelText('Code'), { target: { value: '<i>mine</i>' } });
  fireEvent.click(screen.getByRole('button', { name: 'Allow and use' }));
  await waitFor(() => expect(onSave).toHaveBeenCalledWith('<i>mine</i>'));
  expect(post).toHaveBeenCalledWith(expect.stringMatching(/allowed$/), { html: '<i>mine</i>' });
});

it('does not save what was refused, what is too long, nor while it is off', async () => {
  await i18n.changeLanguage('en');
  vi.spyOn(api, 'post').mockRejectedValue(new Error('no'));
  const onSave = dialog(true);
  const save = screen.getByRole('button', { name: 'Allow and use' });
  fireEvent.click(save);
  expect(await screen.findByRole('alert')).toBeVisible();
  fireEvent.change(screen.getByLabelText('Code'), { target: { value: 'é'.repeat(50_001) } });
  expect(save).toBeDisabled();
  expect(onSave).not.toHaveBeenCalled();
});

it('tells an editor who has to turn it on', async () => {
  await i18n.changeLanguage('en');
  vi.spyOn(api, 'post').mockResolvedValue({ enabled: false, allowed: false });
  dialog(false);
  expect(await screen.findByText(/An administrator turns it on/)).toBeVisible();
  expect(screen.getByRole('button', { name: 'Allow and use' })).toBeDisabled();
});

it('says who let a code run, and turns all of them off', async () => {
  await i18n.changeLanguage('en');
  vi.spyOn(api, 'post').mockResolvedValue({
    enabled: true,
    allowed: true,
    by: 'Ana <b>',
    at: '2026-12-26T12:00:00Z',
  });
  vi.spyOn(api, 'get').mockResolvedValue({ enabled: true });
  const put = vi.spyOn(api, 'put').mockResolvedValue({ enabled: false });
  wrapped(
    <>
      <OwnCodeSign code="<b>" />
      <OwnCodePanel />
    </>,
  );
  expect(await screen.findByText(/Code allowed by Ana <b> on 12\/26\/2026/)).toBeVisible();
  fireEvent.click(await screen.findByRole('switch'));
  await waitFor(() => expect(put).toHaveBeenCalledWith(expect.any(String), { enabled: false }));
});
