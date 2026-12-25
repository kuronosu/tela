// Serves the examples in `astro dev`: public/kit at /kit/ and public/apps at
// /apps/, which scripts/build-apps.sh writes, folders with an index.html for each
// page of an app. The dev server itself neither opens the index.html of a folder
// of public/ nor sees the files that another build writes while it runs.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../public/', import.meta.url));
const types = {
	'.html': 'text/html; charset=utf-8',
	'.js': 'text/javascript; charset=utf-8',
	'.json': 'application/json',
	'.png': 'image/png',
	'.svg': 'image/svg+xml',
	'.ttf': 'font/ttf',
	'.wasm': 'application/wasm',
	'.webmanifest': 'application/manifest+json',
};

export function exampleApps() {
	return {
		name: 'tela-example-apps',
		hooks: {
			'astro:server:setup': ({ server }) => {
				server.middlewares.use((req, res, next) => {
					const url = new URL(req.url, 'http://localhost');
					if (!/^\/(kit|apps\/[a-z]+)(\/|$)/.test(url.pathname)) return next();
					let file = path.join(root, url.pathname); // the URL has no ".." left
					if (fs.statSync(file, { throwIfNoEntry: false })?.isDirectory()) {
						if (!url.pathname.endsWith('/')) {
							res.writeHead(302, { Location: url.pathname + '/' + url.search }).end();
							return;
						}
						file = path.join(file, 'index.html');
					}
					if (!fs.existsSync(file)) {
						res.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' });
						res.end('This app has no such page, or is not built here: run scripts/build-apps.sh in site/ and reload.');
						return;
					}
					res.writeHead(200, { 'Content-Type': types[path.extname(file)] ?? 'application/octet-stream', 'Cache-Control': 'no-cache' });
					fs.createReadStream(file).pipe(res);
				});
			},
		},
	};
}
