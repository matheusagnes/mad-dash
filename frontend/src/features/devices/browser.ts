/** What this browser can do about notices, and the device that it is for the server. */
const KEY = 'md.device';

export interface Address {
  endpoint: string;
  p256dh: string;
  auth: string;
}

/** An iPhone only has them after the studio is in its home screen. */
export function noticesWork(): boolean {
  return 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window;
}

export function isApplePhone(): boolean {
  return (
    /iPhone|iPad|iPod/.test(navigator.userAgent) ||
    // An iPad says that it is a Mac.
    (navigator.userAgent.includes('Macintosh') && navigator.maxTouchPoints > 1)
  );
}

export function isInstalled(): boolean {
  return (
    window.matchMedia('(display-mode: standalone)').matches ||
    (navigator as Navigator & { standalone?: boolean }).standalone === true
  );
}

/** The id of the device that this browser is, whoever turned it on. */
export function thisDevice(): number | null {
  try {
    return Number(localStorage.getItem(KEY)) || null;
  } catch {
    return null;
  }
}

export function rememberDevice(id: number | null): void {
  try {
    if (id === null) localStorage.removeItem(KEY);
    else localStorage.setItem(KEY, String(id));
  } catch {
    // Without storage the device goes on, and the list does not say which one is this.
  }
}

const isSame = (one: ArrayBuffer | null, other: Uint8Array) => {
  const bytes = new Uint8Array(one ?? new ArrayBuffer(0));
  return bytes.length === other.length && bytes.every((byte, at) => byte === other[at]);
};

const encode = (key: ArrayBuffer | null) =>
  btoa(String.fromCharCode(...new Uint8Array(key ?? new ArrayBuffer(0))))
    .replaceAll('+', '-')
    .replaceAll('/', '_')
    .replaceAll('=', '');

const decode = (key: string) =>
  Uint8Array.from(atob(key.replaceAll('-', '+').replaceAll('_', '/')), (letter) =>
    letter.charCodeAt(0),
  );

/** Asks the browser where to write. The person has to have said yes before. */
export async function addressHere(key: string): Promise<Address> {
  await navigator.serviceWorker.register('/notices.js');
  const { pushManager } = await navigator.serviceWorker.ready;
  const applicationServerKey = decode(key);
  let known = await pushManager.getSubscription();
  if (known && !isSame(known.options.applicationServerKey, applicationServerKey)) {
    // It was of another installation, or this one has a new key.
    await known.unsubscribe();
    known = null;
  }
  const subscription =
    known ?? (await pushManager.subscribe({ userVisibleOnly: true, applicationServerKey }));
  return {
    endpoint: subscription.endpoint,
    p256dh: encode(subscription.getKey('p256dh')),
    auth: encode(subscription.getKey('auth')),
  };
}

/** The service that carries the notices refuses the ones to here from now on. */
export async function forgetHere(): Promise<void> {
  rememberDevice(null);
  if (!noticesWork()) return;
  const registration = await navigator.serviceWorker.getRegistration('/');
  await (await registration?.pushManager.getSubscription())?.unsubscribe();
}
