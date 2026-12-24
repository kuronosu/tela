// Serves the kit gallery at /kit/ in `astro dev`: public/kit, which
// scripts/build-kit.sh writes. A host opens the index.html of a folder; the dev
// server does not do it for public/.
import fs from 'node:fs';
import { fileURLToPath } from 'node:url';

const index = fileURLToPath(new URL('../public/kit/index.html', import.meta.url));

export function kitGallery() {
	return {
		name: 'tela-kit-gallery',
		hooks: {
			'astro:server:setup': ({ server }) => {
				server.middlewares.use((req, res, next) => {
					const [path, query] = req.url.split('?');
					if (path === '/kit') {
						res.writeHead(302, { Location: '/kit/' + (query ? '?' + query : '') }).end();
					} else if (path !== '/kit/') {
						next();
					} else if (fs.existsSync(index)) {
						res.setHeader('Content-Type', 'text/html; charset=utf-8');
						res.end(fs.readFileSync(index));
					} else {
						res.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' });
						res.end('The kit gallery is not built here. Run scripts/build-kit.sh in site/ and reload.');
					}
				});
			},
		},
	};
}
