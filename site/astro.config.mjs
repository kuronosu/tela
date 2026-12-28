import { defineConfig } from 'astro/config';
import { satteri } from '@astrojs/markdown-satteri';
import starlight from '@astrojs/starlight';
import starlightLinksValidator from 'starlight-links-validator';
import { syncWiki, wikiWatcher } from './scripts/sync-wiki.mjs';
import { exampleApps } from './scripts/apps.mjs';

// Sync docs/wiki into src/content/docs/docs before Astro reads the content.
const sidebar = syncWiki();

// The landing page imports Go sources with ?raw, and Astro's dev server then
// asks Vite for each file without it too. Vite reads that as JavaScript and
// warns that its import (...) cannot be analyzed; nothing uses the module.
const goIsNoModule = {
	name: 'go-is-no-module',
	enforce: 'pre',
	load(id) {
		if (id.endsWith('.go')) return 'export {}';
	},
};

export default defineConfig({
	site: 'https://telaui.dev',
	markdown: {
		// No smart punctuation: it turns the "--" of a flag in a heading into a
		// dash, so the anchor is not the one the same page has on GitHub's wiki.
		processor: satteri({ features: { smartPunctuation: false } }),
	},
	vite: {
		plugins: [goIsNoModule],
		server: {
			fs: {
				// The landing page imports files from outside site/: the screenshots
				// of ../docs/images and the source of ../examples/counter (?raw). Paths
				// are relative to site/, which stays allowed through '.'.
				allow: ['.', '../docs/images', '../examples/counter', '../examples/whiteboard/testdata'],
			},
		},
	},
	integrations: [
		wikiWatcher(),
		exampleApps(),
		starlight({
			title: 'Tela',
			// The header shows the large mark (one file for light and dark), redrawn
			// on whole pixels for 32 and 40 px: see src/components/SiteTitle.astro.
			components: {
				SiteTitle: './src/components/SiteTitle.astro',
				Hero: './src/components/Hero.astro',
			},
			favicon: '/favicon.svg',
			head: [
				{ tag: 'link', attrs: { rel: 'icon', href: '/favicon.ico', sizes: '16x16 32x32 48x48' } },
				{ tag: 'link', attrs: { rel: 'apple-touch-icon', href: '/apple-touch-icon.png' } },
				{ tag: 'meta', attrs: { property: 'og:image', content: 'https://telaui.dev/og.png' } },
				{ tag: 'meta', attrs: { property: 'og:image:width', content: '1280' } },
				{ tag: 'meta', attrs: { property: 'og:image:height', content: '640' } },
				{ tag: 'meta', attrs: { name: 'twitter:card', content: 'summary_large_image' } },
				{ tag: 'meta', attrs: { name: 'twitter:image', content: 'https://telaui.dev/og.png' } },
			],
			description:
				'A UI framework in pure Go, for the desktop and the browser, and as an experiment for phones. No cgo, no webview, no native toolkits. Tailwind classes, React-style hooks.',
			social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/kuronosu/tela' }],
			sidebar,
			customCss: ['@fontsource-variable/inter', './src/styles/custom.css'],
			plugins: [starlightLinksValidator()],
		}),
	],
});
