// The page's part of the notifications of a site with a service worker
// (ADR-442). A click that opened the page comes before the program runs: what
// the worker says is kept until the program takes it (on).
if (navigator.serviceWorker) {
	const q = (window.telaNotify = []);
	navigator.serviceWorker.addEventListener('message', (e) => e.data?.tela && (q.on ? q.on(e.data.tela) : q.push(e.data.tela)));
	// The loader registers the worker; another one of the host's is no help.
	navigator.serviceWorker.ready.then((r) => r.active.scriptURL.endsWith('/tela-sw.js') && (q.worker = r));
}
