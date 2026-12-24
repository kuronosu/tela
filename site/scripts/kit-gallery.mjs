// Serves the kit gallery at /kit/ in `astro dev`: public/kit, which
// scripts/build-kit.sh writes, a folder with an index.html for each page of the
// gallery. The dev server itself neither opens the index.html of a folder of
// public/ nor sees the files that another build writes while it runs.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../public/kit/', import.meta.url));
const types = {
	'.html': 'text/html; charset=utf-8',
	'.json': 'application/json',
	'.png': 'image/png',
	'.svg': 'image/svg+xml',
	'.ttf': 'font/ttf',
	'.wasm': 'application/wasm',
	'.webmanifest': 'application/manifest+json',
};

export function kitGallery() {
	return {
		name: 'tela-kit-gallery',
		hooks: {
			'astro:server:setup': ({ server }) => {
				server.middlewares.use((req, res, next) => {
					const url = new URL(req.url, 'http://localhost');
					if (!/^\/kit(\/|$)/.test(url.pathname)) return next();
					let file = path.join(root, url.pathname.slice('/kit'.length)); // the URL has no ".." left
					if (fs.statSync(file, { throwIfNoEntry: false })?.isDirectory()) {
						if (!url.pathname.endsWith('/')) {
							res.writeHead(302, { Location: url.pathname + '/' + url.search }).end();
							return;
						}
						file = path.join(file, 'index.html');
					}
					if (!fs.existsSync(file)) {
						res.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' });
						res.end('The kit gallery has no such page, or is not built here: run scripts/build-kit.sh in site/ and reload.');
						return;
					}
					res.writeHead(200, { 'Content-Type': types[path.extname(file)] ?? 'application/octet-stream', 'Cache-Control': 'no-cache' });
					fs.createReadStream(file).pipe(res);
				});
			},
		},
	};
}
