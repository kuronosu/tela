// The service worker of a site built with tela build -web -offline (ADR-365):
// it keeps every file of one build, and opens the app from them when there is
// no network. The network comes first for all whose name stays, so that a new
// build shows at the next load; a file whose name has the hash of its content
// comes from the cache first. Nothing is added after the install: a cache is
// one build, whole. It never answers for a function, a stream or a socket of
// the app's server (_tela/), nor for any file that it does not have.
//
// CONFIG: version, of all the files and of this one; hashed, the files whose name has their
// hash, as [name, has compressed copies]; z, those copies as [extension,
// DecompressionStream format]; pages, the files whose name stays; shell, the
// page of any address; wasm, the program's file, "" for a site without one,
// whose pages say the version.
((cfg) => {
	const root = new URL('./', location.href);
	const prefix = 'tela ' + root.href + ' '; // one app of many on a host
	const name = prefix + cfg.version;
	const hashed = new Set(cfg.hashed.map((f) => f[0]));
	const pages = new Set(cfg.pages);
	const url = (file) => new URL(file, root).href;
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
			if (k.startsWith(prefix) && k != name) await caches.delete(k);
		}
	})()));

	const cached = async (file) => (await caches.open(name)).match(url(file), { ignoreVary: true });

	// open is the page to show for an address without a network.
	const open = async (path) => {
		const p = path.replace(/\/$/, '');
		for (const file of [p || 'index.html', p ? p + '/index.html' : '', cfg.shell, 'index.html']) {
			const r = pages.has(file) && await cached(file);
			if (r) return r;
		}
		return Response.error();
	};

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
			e.respondWith(fetch(r).catch(() => open(path)));
		} else if (pages.has(path)) {
			e.respondWith(fetch(r).catch(async () => (await cached(path)) || Response.error()));
		}
	});
})(CONFIG);
