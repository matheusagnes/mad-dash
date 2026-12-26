// Shows the notices of the studio, and opens the page of the one that somebody touches. It keeps
// nothing and answers no request: the pages always come from the server.

self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()));

// Only a page of here, whatever the notice says.
const pageOf = (path) => {
  const url = new URL(path || '/', self.location.origin);
  return url.origin === self.location.origin ? url.pathname + url.search : '/';
};

self.addEventListener('push', (event) => {
  let notice = {};
  try {
    notice = event.data.json();
  } catch {
    // The browser wants something shown for every message.
  }
  const page = pageOf(notice.path);
  event.waitUntil(
    self.registration.showNotification(notice.title || 'mad-dash', {
      body: notice.body || '',
      icon: '/icons/icon-192.png',
      badge: '/icons/badge-96.png',
      // A newer one about the same page takes the place of the one before, and sounds again.
      tag: page,
      renotify: true,
      data: { page },
    }),
  );
});

self.addEventListener('notificationclick', (event) => {
  event.notification.close();
  const page = event.notification.data.page;
  event.waitUntil(
    (async () => {
      const open = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
      // Public links and the page of the embed are not the studio, though they are in this address.
      const studio = open.filter((client) => {
        const { pathname } = new URL(client.url);
        return !pathname.startsWith('/p/') && !pathname.endsWith('.html');
      });
      const window = studio.find((client) => client.focused) ?? studio[0];
      if (!window) return self.clients.openWindow(page);
      // The session is of that window. It goes there by itself, so what is not saved is asked about.
      await window.focus();
      window.postMessage({ kind: 'notice', page });
    })(),
  );
});
