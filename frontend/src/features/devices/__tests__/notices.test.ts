import { readFileSync } from 'node:fs';
import { expect, it, vi } from 'vitest';

const code = readFileSync('public/notices.js', 'utf8');

/** Runs the service worker with the windows that are open. */
function worker(urls: string[]) {
  const handlers: Record<string, (event: object) => void> = {};
  const windows = urls.map((url) => ({
    url,
    focused: false,
    focus: vi.fn(),
    postMessage: vi.fn(),
  }));
  const self = {
    location: { origin: 'https://bi.example.com' },
    addEventListener: (name: string, handler: (event: object) => void) =>
      (handlers[name] = handler),
    skipWaiting: vi.fn(),
    registration: { showNotification: vi.fn(async () => {}) },
    clients: { matchAll: async () => windows, openWindow: vi.fn(), claim: vi.fn() },
  };
  new Function('self', code)(self);
  const send = async (name: string, event: object) => {
    let done: unknown;
    handlers[name]({ ...event, waitUntil: (work: unknown) => (done = work) });
    await done;
  };
  return { self, windows, send };
}

const touch = (page: string) => ({ notification: { close: vi.fn(), data: { page } } });

it('shows what came, and only opens pages of here', async () => {
  const { self, send } = worker([]);
  const show = self.registration.showNotification;
  await send('push', {
    data: { json: () => ({ title: 'Receita', body: '35 > 30', path: '/widgets/a?tab=1' }) },
  });
  expect(show).toHaveBeenLastCalledWith(
    'Receita',
    expect.objectContaining({ body: '35 > 30', data: { page: '/widgets/a?tab=1' } }),
  );
  for (const path of ['https://evil.example/x', '//evil.example/x', 'javascript:alert(1)']) {
    await send('push', { data: { json: () => ({ title: 'x', path }) } });
    expect(show).toHaveBeenLastCalledWith('x', expect.objectContaining({ data: { page: '/' } }));
  }
  await send('push', { data: null });
  expect(show).toHaveBeenLastCalledWith('mad-dash', expect.anything());
});

it('goes there in the window of the studio, and never in one of a public link', async () => {
  const { self, windows, send } = worker([
    'https://bi.example.com/p/token',
    'https://bi.example.com/embed.html?token=x',
    'https://bi.example.com/dashboards',
  ]);
  await send('notificationclick', touch('/widgets/a'));
  expect(windows[2].focus).toHaveBeenCalled();
  expect(windows[2].postMessage).toHaveBeenCalledWith({ kind: 'notice', page: '/widgets/a' });
  expect(windows[0].postMessage).not.toHaveBeenCalled();
  expect(self.clients.openWindow).not.toHaveBeenCalled();
});

it('opens a window when there is none', async () => {
  const { self, send } = worker(['https://bi.example.com/p/token']);
  await send('notificationclick', touch('/widgets/a'));
  expect(self.clients.openWindow).toHaveBeenCalledWith('/widgets/a');
});
