// Retired service worker. Earlier releases registered an offline cache that
// could keep serving an outdated dashboard. This version clears those caches
// and unregisters itself so browsers always load the current build.
self.addEventListener('install', () => self.skipWaiting());

self.addEventListener('activate', (event) => {
    event.waitUntil(
        (async () => {
            const keys = await caches.keys();
            await Promise.all(keys.map((k) => caches.delete(k)));
            await self.registration.unregister();
            const clients = await self.clients.matchAll({ type: 'window' });
            clients.forEach((c) => c.navigate(c.url));
        })()
    );
});
