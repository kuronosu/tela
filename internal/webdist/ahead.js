// The script of a page with a screen rendered ahead (ADR-352), before the
// loader's.
//
// CONFIG: the address in the app of the screen, null when a server made it
// for the address that was asked for.
((at) => {
	const d = document;
	// A host may answer another address with this page (a rewrite): the
	// screen is not the one of that address, and is not shown.
	const path = (url) => url.pathname.replace(/\/(index\.html)?$/, '');
	if (at != null && path(location) != path(new URL('./' + at, d.baseURI))) d.documentElement.classList.add('tela-other');
	// Links work at once. What else the visitor does here is for the program,
	// which takes it before its first frame (internal/core/ahead.go): what was
	// typed, checked or chosen in the fields, the focus, the last button that was
	// pressed, and how far the page and the boxes in it are scrolled. An
	// element is known by its place among those of its kind, and by its words, or
	// its name when it is checked or chosen.
	const typed = new Set();
	let pressed, held;
	const screen = () => d.getElementById('tela-ahead');
	const on = (type, f) => d.addEventListener(type, (e) => screen()?.contains(e.target) && f(e), true);
	on('input', (e) => typed.add(e.target));
	on('click', (e) => { pressed = e.target.closest('button') || pressed; });
	// Once the program starts the app lies over the screen, and a press that began
	// before ends on it, without a click.
	on('pointerdown', (e) => { held = e.button ? null : e.target.closest('button'); });
	addEventListener('pointercancel', () => { held = null; }, true);
	addEventListener('pointerup', (e) => {
		const r = held?.getBoundingClientRect();
		if (r && e.clientX >= r.left && e.clientX < r.right && e.clientY >= r.top && e.clientY < r.bottom) pressed = held;
		held = null;
	}, true);
	on('submit', (e) => {
		// It is for the program's OnSubmit.
		e.preventDefault();
		pressed = e.submitter || pressed;
	});
	// file is a path of the program's for the file of a field.
	const file = (f) => f && window.telaFiles ? telaFiles.mount([[f.name, f]]) + '/' + f.name : '';
	const about = (el) => {
		const button = el.localName == 'button';
		const all = [...screen().querySelectorAll(button ? 'button' : 'input:not([type=hidden]),select,textarea')];
		const words = el.getAttribute('aria-label') || (button ? el.textContent : el.placeholder);
		return { button, at: all.indexOf(el), of: all.length, words, name: el.name, value: el.type == 'file' ? file(el.files[0]) : el.value, checked: el.checked, start: el.selectionStart, end: el.selectionEnd };
	};
	// The page scrolls in the screen when that has the window's height, else in
	// what the screen is in, which is another element once the program starts.
	const scrolled = () => {
		const s = screen();
		const said = (el, at, of) => ({ at, of, words: el.getAttribute('aria-label') || '', x: el.scrollLeft, y: el.scrollTop });
		const moved = (el) => el.scrollLeft || el.scrollTop;
		const inside = [...s.querySelectorAll('*')];
		const boxes = !inside.some(moved) ? [] : inside.filter((el) => el.localName != 'textarea' && /auto|scroll/.test(getComputedStyle(el).overflow));
		const page = [s, s.parentNode, d.getElementById('tela')].filter(moved).map((el) => said(el, -1, 0));
		return [...page, ...boxes.map((el, i) => moved(el) && said(el, i, boxes.length)).filter(Boolean)];
	};
	window.telaAhead = () => {
		const el = d.activeElement;
		const has = (el) => el && screen()?.contains(el) && !d.documentElement.classList.contains('tela-other');
		return {
			fields: [...typed].filter(has).map(about),
			focus: has(el) && el.matches('input,select,textarea,button') ? about(el) : null,
			click: has(pressed) ? about(pressed) : null,
			scrolled: has(screen()) ? scrolled() : [],
		};
	};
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
