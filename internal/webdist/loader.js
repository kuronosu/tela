// The loader of a Tela app in a page (ADR-350). It runs in the head, after
// Go's wasm_exec.js: it starts the download at once, runs the program when
// the page is parsed, and says so when the program cannot load or ends.
//
// CONFIG: wasm, the program's file; z, its precompressed copies as
// [extension, DecompressionStream format]; size, its bytes; title; fonts, the
// font files by family (fontFile in fonts.go); font, the one to fetch at once;
// sw, the service worker of a site that works offline.
((cfg) => {
	const d = document;
	const dev = window.telaDev; // tela dev -web's script (dev.js)
	const el = (tag, id, ...children) => {
		const e = d.createElement(tag);
		if (id) e.id = id;
		e.append(...children);
		return e;
	};
	const parsed = new Promise((ok) => d.readyState == 'loading' ? d.addEventListener('DOMContentLoaded', ok) : ok());

	// The bar of the download: the style shows it after 300 ms.
	const fill = el('i');
	const bar = el('div', 'tela-bar', fill);
	bar.setAttribute('role', 'progressbar');
	bar.ariaLabel = cfg.title;

	// fail puts a message over the page, once: a program that ended must not
	// leave a picture that answers nothing.
	let over;
	const fail = async (title, text, button = 'Try again') => {
		if (over) return;
		over = 1;
		await parsed;
		bar.remove();
		const b = el('button', '', button);
		b.onclick = () => location.reload();
		const m = el('div', 'tela-end', el('b', '', title), el('p', '', text), b);
		m.setAttribute('role', 'alert');
		d.body.append(m);
		b.focus();
	};

	// The program's output, printed in one piece per turn of the event loop.
	let out = '';
	const utf8 = new TextDecoder();
	const flush = (level) => {
		if (out) {
			console[level](out.trimEnd());
			dev?.output(out);
		}
		out = '';
	};
	fs.writeSync = (fd, buf) => {
		if (!out) queueMicrotask(() => flush('log'));
		out += utf8.decode(buf, { stream: true });
		if (out.length > 9999) flush('log');
		return buf.length;
	};

	const go = new Go();
	Object.assign(go.env, window.telaFiles?.env, dev?.env); // files.js, for a program that uses files
	// Once the program ended, the timers and listeners it left must not call
	// into it. (A timer repeats until its entry is gone, so they go first.)
	const end = () => {
		if (!go._scheduledTimeouts) return;
		go._scheduledTimeouts.clear();
		go._resume = () => {};
	};
	const crashed = () => {
		end();
		if (!dev?.crashed()) fail(cfg.title + ' stopped working', 'Something went wrong. Reload to start it again.', 'Reload');
	};
	go.exit = (code) => {
		flush(code ? 'error' : 'log');
		end();
		if (code) crashed();
		else fail(cfg.title + ' has closed', 'You can close this page too.', 'Open again');
	};
	// An error that leaves the program half way, a trap or the browser's stack
	// that was full, ends it: the next event would find it in the middle of a
	// function. A full stack has no room for a call: it is noted without one,
	// and told later, by the next event if need be.
	let broken, timer;
	const tell = () => {
		flush('log');
		dev?.output(broken + '\n' + broken.stack + '\n');
		crashed();
	};
	const resume = go._resume;
	go._resume = () => {
		try {
			if (!broken) resume.call(go);
		} catch (e) {
			if (!go.exited) broken = e;
			throw e;
		} finally {
			if (broken) timer ||= setTimeout(tell);
		}
	};

	// get fetches a file of the app: null when the host has none (some answer
	// every unknown path with a page).
	const get = async (path) => {
		const r = await fetch(path);
		return r.ok && !/html/.test(r.headers.get('content-type')) ? r : null;
	};
	const encoded = (r) => r.headers.get('content-encoding');

	// find fetches the program and sets the page's base to the app's folder,
	// so that relative URLs hold when the app changes the address. The page
	// may be the host's fallback for a deeper one (404.html, a rewrite): then
	// the folder is one above, looked for from the top. A path that begins
	// with two slashes would name another host as the base.
	const find = async () => {
		if (d.querySelector('base')) return get(cfg.wasm);
		const base = el('base');
		const up = location.pathname.replace(/\/+/g, '/').split('/').slice(0, -1);
		const dirs = [up, ...up.map((_, i) => up.slice(0, i + 1))].map((p) => p.join('/') + '/');
		base.href = dirs[0];
		d.head.prepend(base);
		for (const dir of dirs) {
			base.href = dir;
			const r = await get(cfg.wasm);
			if (!r) continue;
			if (dir != dirs[0]) d.querySelectorAll('link').forEach((l) => l.replaceWith(l.cloneNode()));
			return r;
		}
	};

	// open returns the bytes of path from r, the host's answer. A host that
	// does not compress it is asked for a compressed copy, which the page
	// unpacks.
	const open = async (path, r) => {
		if (!r || encoded(r)) return r;
		for (const [ext, format] of cfg.z) {
			let unpack;
			try {
				unpack = new DecompressionStream(format);
			} catch {
				continue;
			}
			r.body.cancel();
			const z = await get(path + ext);
			if (z) return encoded(z) ? z : new Response(z.body.pipeThrough(unpack));
			return get(path);
		}
		return r;
	};

	// The fonts of the page, which internal/core fetches as text needs them:
	// get answers null when the host has no such file.
	// The page's own text may have one already (@font-face, ahead of the
	// program): then the answer is the browser's copy, as it is.
	const fonts = cfg.fonts || {};
	const font = async (path) => {
		const r = await get(path);
		const ours = Object.values(fonts).flat().some((f) => f.url == path || f.latin == path);
		const paged = d.querySelector(`link[as=font][href="${path}"]`);
		return (await (ours && !paged ? open(path, r) : r))?.arrayBuffer();
	};
	let first; // the download of cfg.font, begun before the program runs
	window.telaFonts = {
		files: fonts,
		get(path) {
			const p = path == cfg.font && first || font(path);
			if (p == first) first = null;
			return p;
		},
	};

	const run = async () => {
		const found = await find();
		if (found && cfg.font) (first = font(cfg.font)).catch(() => {}); // the program sees why
		const r = await open(cfg.wasm, found);
		if (!r) {
			// An old page in a cache names a program that a new version
			// replaced: a reload brings the new page.
			const k = 'tela-reload';
			if (sessionStorage[k] != cfg.wasm) {
				sessionStorage[k] = cfg.wasm;
				return location.reload();
			}
			throw new Error('the host has no ' + cfg.wasm);
		}
		const kept = window.telaFiles?.open(); // read while the program arrives
		// The browser keeps its compiled code for the next visit only for the
		// response as it came: a clone is counted, and a response is made
		// anew only for a host that does not know the type.
		(async () => {
			let got = 0;
			for await (const chunk of r.clone().body) {
				got += chunk.length;
				fill.style.transform = `scaleX(${got / cfg.size})`;
			}
		})().catch(() => {}); // no async iterator here: no progress
		const type = 'application/wasm';
		const wasm = r.headers.get('content-type') == type ? r : new Response(r.body, { headers: { 'content-type': type } });
		const load = WebAssembly.instantiateStreaming
			? WebAssembly.instantiateStreaming(wasm, go.importObject)
			: WebAssembly.instantiate(await wasm.arrayBuffer(), go.importObject);
		const { instance } = await load;
		await parsed;
		await kept;
		// The first frame sizes its canvas, which is in the page or takes the
		// place of a screen rendered ahead: the bar is done.
		const app = d.getElementById('tela');
		const seen = new MutationObserver(() => {
			if (!app.querySelector('canvas')?.style.width || d.getElementById('tela-ahead')) return;
			seen.disconnect();
			performance.mark('tela-frame');
			// After the download, which the worker's install then finds in the
			// browser's cache.
			if (cfg.sw) navigator.serviceWorker?.register(cfg.sw).catch(console.warn);
			requestAnimationFrame(() => bar.remove());
		});
		seen.observe(app, { attributes: true, childList: true, subtree: true });
		go.run(instance).catch((e) => {
			broken = e;
			tell();
			throw e;
		});
	};

	parsed.then(() => over || d.body.prepend(bar));
	if (!window.WebAssembly) {
		fail('This browser cannot run ' + cfg.title, 'It needs WebAssembly, which is missing or turned off here.');
		return;
	}
	run().catch((e) => {
		console.error(e);
		if (e instanceof WebAssembly.CompileError || e instanceof WebAssembly.LinkError) {
			fail('This browser cannot run ' + cfg.title, 'Update it, or use another one.');
		} else if (location.protocol == 'file:') {
			fail('This page needs a web server', 'Start one with: tela run -web');
		} else {
			fail(cfg.title + ' could not load', 'Check your connection and try again.');
		}
	});
})(CONFIG);
