import { screen, within, waitFor, act } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { renderWithProviders } from '../__tests__/test-utils';
import { PublishModal } from './PublishModal';
const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('does not publish a failed save, and retries saving before publishing', async () => {
  const published = vi.fn();
  const close = vi.fn();
  const beforePublish = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true);
  server.use(
    http.post('*/api/v1/dashboards/draft/publish', () => {
      published();
      return HttpResponse.json({ data: { version: 1 }, meta: { deduped: false } });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(
    <PublishModal
      open
      onOpenChange={close}
      dashboardUlid="draft"
      beforePublish={beforePublish}
      firstVersion
      changes={[]}
      names={{}}
    />,
  );
  const dialog = screen.getByRole('dialog');
  await user.click(within(dialog).getByRole('button', { name: 'Publicar' }));
  expect(await within(dialog).findByRole('alert')).toHaveTextContent('Nada foi publicado');
  expect(published).not.toHaveBeenCalled();
  expect(close).not.toHaveBeenCalled();
  await user.click(within(dialog).getByRole('button', { name: 'Publicar' }));
  await waitFor(() => expect(close).toHaveBeenCalledWith(false));
  expect(beforePublish).toHaveBeenCalledTimes(2);
  expect(published).toHaveBeenCalledOnce();
});

it('waits for the draft acknowledgement and cannot be dismissed while publishing', async () => {
  const published = vi.fn();
  const close = vi.fn();
  let acknowledge!: (value: boolean) => void;
  const beforePublish = () =>
    new Promise<boolean>((resolve) => {
      acknowledge = resolve;
    });
  server.use(
    http.post('*/api/v1/dashboards/draft/publish', () => {
      published();
      return HttpResponse.json({ data: { version: 1 }, meta: { deduped: false } });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(
    <PublishModal
      open
      onOpenChange={close}
      dashboardUlid="draft"
      beforePublish={beforePublish}
      firstVersion
      changes={[]}
      names={{}}
    />,
  );
  const dialog = screen.getByRole('dialog');
  await user.click(within(dialog).getByRole('button', { name: 'Publicar' }));
  expect(within(dialog).getByRole('button', { name: 'Publicar' })).toBeDisabled();
  await user.keyboard('{Escape}');
  expect(close).not.toHaveBeenCalled();
  expect(published).not.toHaveBeenCalled();
  await act(async () => acknowledge(true));
  await waitFor(() => expect(published).toHaveBeenCalledOnce());
});

it('publishes with Enter, and does not say that the first version has no changes', async () => {
  const published = vi.fn();
  server.use(
    http.post('*/api/v1/dashboards/draft/publish', async ({ request }) => {
      published(await request.json());
      return HttpResponse.json({ data: { version: 1 }, meta: { deduped: false } });
    }),
  );
  renderWithProviders(
    <PublishModal
      open
      onOpenChange={() => {}}
      dashboardUlid="draft"
      beforePublish={() => Promise.resolve(true)}
      firstVersion
      changes={[]}
      names={{}}
    />,
  );
  expect(screen.queryByText('Nenhuma alteração desde a última versão.')).not.toBeInTheDocument();
  await userEvent.type(screen.getByRole('textbox'), 'A primeira{Enter}');
  await waitFor(() => expect(published).toHaveBeenCalledOnce());
  expect(published.mock.calls[0][0]).toMatchObject({ notes: 'A primeira' });
});
