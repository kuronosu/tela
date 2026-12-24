// The page's side of tela dev -web: it runs before the loader. It listens to
// the build events of the server, reloads the page for each good build with
// the app's state in sessionStorage (ADR-113; the program's side is
// internal/core/devrun_js.go), shows build errors and crashes over the page,
// and sends the program's output to the terminal.
//
// CONFIG: session, the tela dev that serves the page; gen, the build it
// holds (0: none); state, whether to keep it.
((cfg) => {
	const key = 'tela-dev';
	const saved = JSON.parse(sessionStorage[key] || '{}');
	delete sessionStorage[key];
	let ended = false;

	const post = (kind, data) => navigator.sendBeacon('/-/tela/' + kind, typeof data == 'string' ? data : JSON.stringify(data));

	// The loader and the program read and fill this object.
	const dev = window.telaDev = {
		env: { TELA_DEV: '1', TELA_DEVLOOP: '1', ...(cfg.state ? {} : { TELA_DEVLOOP_NO_STATE: '1' }) },
		state: saved.state,
		log: '',
		output(text) {
			dev.log = (dev.log + text).slice(-20000);
			post('output', text);
		},
		crashed() {
			if (!ended) {
				ended = true;
				const at = Math.max(dev.log.lastIndexOf('\npanic: '), dev.log.lastIndexOf('\nfatal error: ')) + 1;
				show({ title: 'The app stopped', note: 'The next good build starts it again.', text: dev.log.slice(at) || 'It ended without a message.' });
			}
			return true;
		},
		report(kept, reset, lines) { post('report', { kept, reset, lines }); },
	};

	// The last picture stays under the new program until its first frame.
	if (saved.picture) {
		const style = document.createElement('style');
		style.textContent = `#tela { background: url(${saved.picture}) 0 0 / 100% 100% }`;
		document.head.append(style);
	}

	// The program that comes has the changes: the app's question whether to leave
	// them (internal/platform/web's leave_js.go) is not for a reload of ours.
	// Chromium calls the listeners in the order they came, so this one is here.
	let leaving;
	addEventListener('beforeunload', (e) => leaving && e.stopImmediatePropagation());

	const wait = (ms) => new Promise((ok) => setTimeout(ok, ms));
	const reload = async (keep) => {
		const next = {};
		if (keep && !ended && dev.save) {
			try {
				next.state = await Promise.race([new Promise((ok) => dev.save(ok)), wait(3000)]);
			} catch {} // the program ended: the next one starts fresh
		}
		const canvas = document.querySelector('#tela canvas');
		if (canvas && !ended) {
			try {
				next.picture = canvas.toDataURL('image/webp', 0.8);
			} catch {}
		}
		// Storage has room for about 5 MB: the picture goes before the state.
		for (const v of [next, { state: next.state }]) {
			try {
				sessionStorage[key] = JSON.stringify(v);
				break;
			} catch {
				if (!v.picture) post('output', 'tela dev: the state is too large for the browser to keep; the app starts fresh\n');
			}
		}
		leaving = true;
		location.reload();
	};

	// The panel over the page, as the one of tela dev's window: docked, the
	// app under it still works.
	let panel;
	const hide = () => { panel?.remove(); panel = null; };
	const show = ({ title, note, text }) => {
		if (!document.body) return addEventListener('DOMContentLoaded', () => show({ title, note, text }));
		hide();
		panel = document.createElement('div');
		const root = panel.attachShadow({ mode: 'open' });
		root.innerHTML = `<style>
			section { position: fixed; inset: auto 0 0; z-index: 2147483647; display: flex; flex-direction: column; max-height: min(60vh, 520px); color-scheme: dark; background: #09090b; color: #e4e4e7; border-top: 2px solid #ef4444; border-radius: 12px 12px 0 0; box-shadow: 0 -4px 32px #0006; font: 14px/1.5 system-ui, sans-serif }
			header { padding: 16px 56px 16px 20px }
			b { display: block; color: #f87171; font-size: 16px; font-weight: 600 }
			pre { margin: 0; padding: 12px 20px; overflow: auto; background: #18181b; font: 12px/18px ui-monospace, monospace; white-space: pre-wrap; overflow-wrap: anywhere }
			i { color: #7dd3fc; font-style: normal }
			footer { padding: 8px 20px; color: #a1a1aa; font-size: 12px }
			button { position: absolute; top: 12px; right: 12px; width: 28px; height: 28px; border: 0; border-radius: 6px; background: #27272a; color: inherit; font: inherit; cursor: pointer }
		</style><section role="alert"><header><b></b><span></span></header><pre tabindex="0"></pre><footer>Save a change to rebuild · Esc dismisses this</footer><button aria-label="Dismiss">✕</button></section>`;
		const $ = (s) => root.querySelector(s);
		$('b').textContent = title;
		$('span').textContent = note;
		for (const line of text.trimEnd().split('\n')) {
			// The position at the start of a compiler's line, or of a stack's.
			const at = /^\s*\S+\.go:\d+(:\d+)?/.exec(line);
			if (at) $('pre').append(Object.assign(document.createElement('i'), { textContent: at[0] }));
			$('pre').append(line.slice(at ? at[0].length : 0) + '\n');
		}
		$('button').onclick = hide;
		// The app listens to the whole page: its keys are not for the panel.
		for (const type of ['keydown', 'keyup', 'pointerdown', 'wheel']) panel.addEventListener(type, (e) => e.stopPropagation());
		document.body.append(panel);
	};
	addEventListener('keydown', (e) => {
		if (e.key == 'Escape' && panel) {
			e.stopImmediatePropagation();
			hide();
		}
	}, true);

	// The server sends its whole state on every change and on connection, so
	// a page that missed some catches up.
	new EventSource('/-/tela/events').onmessage = (m) => {
		const s = JSON.parse(m.data);
		if (s.session != cfg.session || s.gen != cfg.gen) return reload(s.keep && cfg.gen > 0);
		if (s.problem) show({ title: s.title, note: cfg.gen ? 'The previous build keeps running above.' : 'The app starts with the first good build.', text: s.problem });
		else if (!ended) hide();
	};
})(CONFIG);
