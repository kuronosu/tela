// The service worker of a site built with tela build -web -offline (ADR-365):
// it keeps every file of one build, and opens the app from them when there is
// no network. The network comes first for all whose name stays, so that a new
// build shows at the next load; a file whose name has the hash of its content
// comes from the cache first. Nothing is added after the install, for a cache is
// one build, whole, but the pages of the app's server that the visitor saw and
// that are the same for everyone, in a cache of their own (ADR-438). It never
// answers for a function, a stream or a socket of the app's server (_tela/), nor
// for any file that it does not have.
// It also shows the notifications of the pages (ADR-442), so that a click
// reaches the app after its page closed.
//
// CONFIG: version, of all the files and of this one; hashed, the files whose name has their
// hash, as [name, has compressed copies]; z, those copies as [extension,
// DecompressionStream format]; pages, the files whose name stays; shell, the
// page of any address; served, whether the app has a server; wasm, the program's
// file, "" for a site without one, whose pages say the version.
((cfg) => {
	const root = new URL('./', location.href);
	const prefix = 'tela ' + root.href + ' '; // one app of many on a host
	const name = prefix + cfg.version;
	const hashed = new Set(cfg.hashed.map((f) => f[0]));
	const pages = new Set(cfg.pages);
	const url = (file) => new URL(file, root).href;
	const seen = name + ' seen';
	// A host may answer an unknown path with a page, HTML or XHTML: a file
	// that is not there yet, in the middle of a deploy, for one.
	const isPage = (r) => /html/i.test(r.headers.get('content-type'));
	const get = async (file, options) => {
		const r = await fetch(url(file), options);
		if (isPage(r) && !file.endsWith('.html')) throw new Error(url(file) + ' is a page');
		// A host may answer 404.html with its status.
		if (!r.ok && !(file == '404.html' && r.status == 404)) throw new Error(url(file) + ': ' + r.status);
		return r;
	};

	// asset is a file whose name has its hash, with a content-encoding, so
	// that the loader does not ask for a compressed copy: for a host that
	// does not compress, the copy is fetched here and unpacked.
	const asset = async ([file, copies]) => {
		const old = await caches.match(url(file), { ignoreVary: true }); // of the last build
		if (old && !isPage(old)) return old;
		const r = await get(file);
		const headers = new Headers(r.headers);
		if (headers.has('content-encoding')) return r;
		headers.set('content-encoding', 'identity');
		headers.delete('content-length');
		for (const [ext, format] of copies ? cfg.z : []) {
			let unpack;
			try {
				unpack = new DecompressionStream(format);
			} catch {
				continue;
			}
			const z = await fetch(url(file + ext));
			if (!z.ok || isPage(z)) continue;
			r.body.cancel();
			return new Response(z.headers.has('content-encoding') ? z.body : z.body.pipeThrough(unpack), { headers });
		}
		return new Response(r.body, { headers });
	};

	// page is a file whose name stays, as the host has it now. A page of HTML
	// gets the app's folder as its base, since it is shown at any address.
	const page = async (file) => {
		const r = await get(file, { cache: 'no-cache' });
		let body = await r.blob();
		const headers = new Headers(r.headers);
		if (file.endsWith('.html')) {
			const html = await body.text();
			// A deploy in the middle of the install: try at the next load.
			if (!html.includes(cfg.wasm || cfg.version)) throw new Error(url(file) + ' is of another build');
			body = html.replace(/<base href="[^"]*">/, '').replace('<meta charset="utf-8">', '$&<base href="' + root.pathname + '">');
			headers.delete('content-encoding');
			headers.delete('content-length');
		}
		return new Response(body, { headers }); // a new one: not "redirected"
	};

	self.addEventListener('install', (e) => e.waitUntil((async () => {
		// Whole or not at all: nothing of an install that failed, or that the
		// browser ended, is for the next one.
		await caches.delete(name);
		const cache = await caches.open(name);
		try {
			await Promise.all([
				...cfg.hashed.map(async (f) => cache.put(url(f[0]), await asset(f))),
				...cfg.pages.map(async (f) => cache.put(url(f), await page(f))),
			]);
		} catch (e) {
			await caches.delete(name);
			throw e;
		}
		await self.skipWaiting();
	})()));

	self.addEventListener('activate', (e) => e.waitUntil((async () => {
		for (const k of await caches.keys()) {
			if (k.startsWith(prefix) && k != name && k != seen) await caches.delete(k);
		}
	})()));

	const cached = async (file) => (await caches.open(name)).match(url(file), { ignoreVary: true });

	// see keeps a page of the app's server for when there is no network, the last
	// 50. A server says "public" only of a page that did not read who asks: one of
	// a visitor's own would be there for the next who uses the browser. An error of
	// the server's says nothing of the page, and leaves the one there is.
	const see = async (url, r) => {
		if (r.status >= 500) return;
		const cache = await caches.open(seen);
		const text = r.ok && !r.redirected && isPage(r) && /\bpublic\b/.test(r.headers.get('cache-control')) && await r.clone().text();
		if (!text || text.includes('.wasm') && !text.includes(cfg.wasm)) return cache.delete(url, { ignoreVary: true });
		await cache.put(url, r);
		for (const k of (await cache.keys()).slice(0, -50)) await cache.delete(k, { ignoreVary: true });
	};

	// open is the page to show for an address without a network.
	const open = async (path, url) => {
		const last = await caches.match(url, { cacheName: seen, ignoreVary: true });
		if (last) return last;
		const p = path.replace(/\/$/, '');
		for (const file of [p || 'index.html', p ? p + '/index.html' : '', cfg.shell, 'index.html']) {
			const r = pages.has(file) && await cached(file);
			if (r) return r;
		}
		return Response.error();
	};

	// A page asks to show a notification, and is told on the port why not, if so.
	// Its data says which page it is, for the click.
	self.addEventListener('message', (e) => {
		const n = e.data?.telaNotify;
		if (!n) return;
		n.options.data.telaFrom = e.source.id;
		e.waitUntil(self.registration.showNotification(n.title, n.options).then(
			() => e.ports[0].postMessage(''),
			(err) => e.ports[0].postMessage(String(err)),
		));
	});

	// notified tells the page that showed a notification of its click or its end.
	// Once that page closed, the link of a click goes to another page of the app,
	// or to one opened for it.
	const notified = (e, closed) => {
		const n = e.notification;
		const d = n.data;
		if (!d?.telaFrom) return;
		if (!closed) n.close();
		e.waitUntil((async () => {
			const all = (await clients.matchAll({ type: 'window', includeUncontrolled: true })).filter((c) => c.url.startsWith(root.href));
			const own = all.find((c) => c.id == d.telaFrom);
			if (own) {
				own.postMessage({ tela: { tag: n.tag, action: e.action, closed } });
				if (!closed) await own.focus();
				return;
			}
			const link = !closed && (e.action ? d.links[e.action] : d.open);
			if (!link) return;
			const to = all[0] || await clients.openWindow(root.href);
			to?.postMessage({ tela: { link, start: !all[0] } });
			await all[0]?.focus();
		})());
	};
	self.addEventListener('notificationclick', (e) => notified(e, false));
	self.addEventListener('notificationclose', (e) => notified(e, true));

	self.addEventListener('fetch', (e) => {
		const r = e.request;
		const at = new URL(r.url);
		if (r.method != 'GET' || r.headers.has('range') || at.origin != root.origin || !at.pathname.startsWith(root.pathname)) return;
		let path = at.pathname.slice(root.pathname.length);
		try {
			path = decodeURIComponent(path);
		} catch {}
		if (path.startsWith('_tela/')) return;
		if (hashed.has(path)) {
			e.respondWith(cached(path).then((c) => c || fetch(r)));
		} else if (r.mode == 'navigate') {
			e.respondWith(fetch(r).then((page) => {
				if (cfg.served) e.waitUntil(see(r.url, page.clone()));
				return page;
			}, () => open(path, r.url)));
		} else if (pages.has(path)) {
			e.respondWith(fetch(r).catch(async () => (await cached(path)) || Response.error()));
		}
	});
})(CONFIG);
