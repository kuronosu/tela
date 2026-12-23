// The script of a page with a screen rendered ahead (ADR-352), before the
// loader's.
//
// CONFIG: the address in the app of the screen.
((at) => {
	const d = document;
	// A host may answer another address with this page (a rewrite): the
	// screen is not the one of that address, and is not shown.
	const path = (url) => url.pathname.replace(/\/(index\.html)?$/, '');
	if (path(location) != path(new URL('./' + at, d.baseURI))) d.documentElement.classList.add('tela-other');
	// Its style is not for what the program puts in the page.
	addEventListener('DOMContentLoaded', () => {
		const ahead = d.getElementById('tela-ahead');
		const gone = new MutationObserver(() => {
			if (ahead.isConnected) return;
			gone.disconnect();
			d.getElementById('tela-css').remove();
		});
		gone.observe(d.getElementById('tela'), { childList: true, subtree: true });
	});
})(CONFIG);
