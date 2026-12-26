import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { Toaster } from '@/shared/ui/sonner';
import { setupTestServer } from '@/test/msw';
import { renewDevice } from '../api';
import { rememberDevice, thisDevice } from '../browser';
import { DevicesPanel } from '../DevicesPanel';
import { waitForInstall } from '../install';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const KEY = btoa('key of the installation');
const DEVICES = '*/api/v1/me/devices';
const device = (id: number, name: string, more = {}) => ({
  id,
  name,
  createdAt: '2026-12-20T10:00:00+00:00',
  lastSentAt: null,
  failed: false,
  ...more,
});

/** A browser with notices, as far as the studio looks at it. */
function browser(permission: NotificationPermission = 'granted') {
  const unsubscribe = vi.fn(async () => true);
  let known: object | null = null;
  const pushManager = {
    getSubscription: async () => known,
    subscribe: vi.fn(async ({ applicationServerKey }: { applicationServerKey: Uint8Array }) => {
      known = {
        endpoint: 'https://web.push.apple.com/phone',
        options: { applicationServerKey: applicationServerKey.buffer },
        getKey: (name: string) => new TextEncoder().encode(name).buffer,
        unsubscribe,
      };
      return known;
    }),
  };
  vi.stubGlobal('PushManager', class {});
  vi.stubGlobal('Notification', { permission, requestPermission: async () => permission });
  Object.defineProperty(navigator, 'serviceWorker', {
    configurable: true,
    value: {
      register: vi.fn(async () => ({})),
      ready: Promise.resolve({ pushManager }),
      getRegistration: async () => ({ pushManager }),
    },
  });
  return { pushManager, unsubscribe };
}

function serve(devices: object[]) {
  const sent: unknown[] = [];
  server.use(
    http.get(DEVICES, () => HttpResponse.json({ data: { key: KEY, devices } })),
    http.post(DEVICES, async ({ request }) => {
      sent.push(await request.json());
      devices.push(device(7, 'Chrome, Android'));
      return HttpResponse.json({ data: devices.at(-1) }, { status: 201 });
    }),
  );
  return sent;
}

beforeEach(() => rememberDevice(null));
afterEach(() => {
  vi.unstubAllGlobals();
  Reflect.deleteProperty(navigator, 'serviceWorker');
});

it('turns the notices on in this device, and says which one it is', async () => {
  browser();
  const sent = serve([device(3, 'Safari, macOS', { failed: true })]);
  const user = userEvent.setup();
  renderWithProviders(<DevicesPanel />);
  expect(await screen.findByText(/O último aviso não chegou/)).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Avisar neste aparelho' }));
  const here = await screen.findByText('Chrome, Android (este aparelho)');
  expect(sent).toEqual([
    { endpoint: 'https://web.push.apple.com/phone', p256dh: 'cDI1NmRo', auth: 'YXV0aA' },
  ]);
  expect(screen.queryByRole('button', { name: 'Avisar neste aparelho' })).not.toBeInTheDocument();

  let removed = '';
  server.use(
    http.delete(`${DEVICES}/:id`, ({ params }) => {
      removed = String(params.id);
      return new HttpResponse(null, { status: 204 });
    }),
  );
  await user.click(within(here.closest('li')!).getByRole('button', { name: /Remover/ }));
  await waitFor(() => expect(removed).toBe('7'));
  await waitFor(() => expect(thisDevice()).toBeNull());
});

it('says what to do when the browser refuses', async () => {
  browser('denied');
  const sent = serve([]);
  renderWithProviders(
    <>
      <DevicesPanel />
      <Toaster />
    </>,
  );
  await userEvent.click(await screen.findByRole('button', { name: 'Avisar neste aparelho' }));
  expect(await screen.findByText(/Libere as notificações/)).toBeInTheDocument();
  expect(sent).toEqual([]);
});

it('explains the home screen to who has an iPhone, and offers nothing that does not work', async () => {
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (iPhone; CPU iPhone OS 19)');
  serve([]);
  renderWithProviders(<DevicesPanel />);
  expect(await screen.findByText(/Adicionar à Tela de Início/)).toBeInTheDocument();
  expect(screen.queryByRole('button')).not.toBeInTheDocument();
});

it('installs the app when the browser offers it', async () => {
  serve([]);
  waitForInstall();
  renderWithProviders(<DevicesPanel />);
  const prompt = vi.fn(async () => ({ outcome: 'accepted' }));
  act(() => {
    window.dispatchEvent(Object.assign(new Event('beforeinstallprompt'), { prompt }));
  });
  await userEvent.click(await screen.findByRole('button', { name: 'Instalar o aplicativo' }));
  expect(prompt).toHaveBeenCalledOnce();
  await waitFor(() => expect(screen.queryByRole('button')).not.toBeInTheDocument());
});

it('ends the notices in a browser where somebody else signed in', async () => {
  const { pushManager, unsubscribe } = browser();
  serve([]);
  await pushManager.subscribe({ applicationServerKey: new Uint8Array([1]) });
  let status = 500;
  server.use(
    http.put(`${DEVICES}/9`, () =>
      HttpResponse.json({ error: { code: 'resource.not_found', message: '' } }, { status }),
    ),
  );
  rememberDevice(9);
  unsubscribe.mockClear();
  await renewDevice();
  expect(thisDevice()).toBe(9); // a server that failed says nothing about whose it is

  status = 404;
  await renewDevice();
  expect(thisDevice()).toBeNull();
  expect(unsubscribe).toHaveBeenCalled();
});
