// The service worker of a site that was built with -offline and no longer is
// (ADR-365): a browser that has the former one finds this in its place at its
// next visit, which deletes what that one kept and removes itself.
((cfg) => {
	const prefix = 'tela ' + new URL('./', location.href).href + ' ';
	self.addEventListener('install', () => self.skipWaiting());
	self.addEventListener('activate', (e) => e.waitUntil((async () => {
		for (const k of await caches.keys()) {
			if (k.startsWith(prefix)) await caches.delete(k);
		}
		await self.registration.unregister();
	})()));
})(CONFIG);
