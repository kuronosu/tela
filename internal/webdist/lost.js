// The script of 404.html on a site without a program, whose only one it is: a
// static host shows that page for an address of any depth, and only the page
// itself can tell which folder the site is in, which may not be the host's
// root. The folder is the first one from the top that has this same page, as
// loader.js looks for that of a program.
//
// CONFIG: what this page has and no other.
(async (mark) => {
	const d = document;
	// A path that begins with two slashes would name another host.
	const up = location.pathname.replace(/\/+/g, '/').split('/').slice(1, -1);
	for (let i = 0, dir = '/'; up.length; dir += up[i++] + '/') {
		const r = await fetch(dir + '404.html').catch(() => {});
		if (r?.ok && (await r.text()).includes(mark)) {
			if (d.readyState == 'loading') await new Promise((ok) => d.addEventListener('DOMContentLoaded', ok));
			if (i) {
				d.querySelector('base').href = dir;
				d.documentElement.innerHTML += ''; // its links, fonts and pictures, from there
			}
			return;
		}
		if (i == up.length) return;
	}
})(CONFIG);
