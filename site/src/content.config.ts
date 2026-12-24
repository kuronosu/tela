import { defineCollection } from 'astro:content';
import { docsLoader, i18nLoader } from '@astrojs/starlight/loaders';
import { docsSchema, i18nSchema } from '@astrojs/starlight/schema';

export const collections = {
	docs: defineCollection({ loader: docsLoader(), schema: docsSchema() }),
	// The reference pages have a section "Overview": the first line of the
	// contents, the top of the page, has another name.
	i18n: defineCollection({ loader: i18nLoader(), schema: i18nSchema() }),
};
