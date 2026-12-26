// The files of a Tela app in a page (ADR-353): Node's fs, which Go's os
// package calls, over a tree in memory that IndexedDB keeps. It is loaded
// before the program starts, and each change is sent to the database as soon
// as the program gives the browser its turn back. Every call answers before
// it returns: the program may read a file inside a handler of the browser's,
// which cannot wait.
//
// The app's tabs share the database, each with a tree of its own: a tab writes
// only the files it changed and tells the others, which read them. The last
// change of a file has it, whole.
//
// telaFiles.open() loads the tree kept for the app's folder of the site and
// says when the program may start. mount, save and send are for the dialogs
// and drops (internal/platform/web), and watchers, functions called with each
// path that changed, for internal/watch.
window.telaFiles = (() => {
	const home = '/home/web', DIR = 0o40000, FILE = 0o100000;
	const fail = (code) => {
		throw Object.assign(new Error(code), { code });
	};

	// A node is a directory with children c, or a file with n bytes at the
	// start of d; b is the Blob of a file of the user's that nothing wrote.
	let ino = 0, cwd = home;
	const node = (m, t = Date.now()) => ({ m, t, i: ++ino, n: 0, ...(m & DIR ? { c: new Map() } : { d: new Uint8Array() }) });
	const root = node(DIR | 0o755);
	const full = (p) => {
		const out = [];
		for (const s of (p[0] == '/' ? p : cwd + '/' + p).split('/')) {
			if (s == '..') out.pop();
			else if (s && s != '.') out.push(s);
		}
		return '/' + out.join('/');
	};
	const look = (p) => full(p).split('/').reduce((n, s) => !s || !n ? n : n.c ? n.c.get(s) : fail('ENOTDIR'), root);
	const find = (p) => look(p) || fail('ENOENT');
	// at returns the directory of a path, the name in it and the whole path.
	const at = (p, dir) => {
		p = full(p);
		const i = p.lastIndexOf('/');
		dir ||= find(p.slice(0, i) || '/');
		return dir.c ? [dir, p.slice(i + 1), p] : fail('ENOTDIR');
	};
	const put = (p, n) => {
		const [dir, name] = at(p, full(p).split('/').slice(0, -1).reduce((d, s) => {
			if (s && !d.c.has(s)) d.c.set(s, node(DIR | 0o755));
			return s ? d.c.get(s) : d;
		}, root));
		dir.c.set(name, n);
	};
	// own is at for a change there; drop takes the name out and returns the path.
	const own = (p) => at(p)[0].ro ? fail('EROFS') : at(p);
	const drop = (p) => {
		const [dir, name, q] = own(p);
		dir.c.delete(name);
		return q;
	};

	// The database has a node at its path, and what is in a file in pieces, at
	// its path and where they start. Chromium takes a larger value from the
	// page after the page asked to keep it: too late for one that ends.
	const PIECE = 60000;
	const pieces = (p) => IDBKeyRange.bound([p], [p, []]);

	// What changed, for the database, the other tabs and the watchers. The
	// folders of /tmp and /files end with the page. dirty has what the database
	// lacks, from before it answered too, with the time of the change, and
	// sending what is on its way: none of it is read from there, unless another
	// tab wrote it later.
	let db, tabs, ready, timer, strict, busy = 0, stamp = 0;
	// The bytes the browser still gives, a lot until it says.
	let room = 1e15;
	const dirty = new Map(), sending = new Map(), watchers = new Set();
	const tell = (p) => watchers.size && queueMicrotask(() => watchers.forEach((f) => f(p)));
	// The time of a change is the version of the file: none is given twice, by
	// this tab or another.
	const tab = Math.random();
	const kept = (p) => !/^\/(tmp|files)\b/.test(p);
	const changed = (p, n) => {
		tell(p);
		if (kept(p)) {
			// Its turn is now: whole returns nothing.
			if (n) n.next = whole(n);
			dirty.set(p, stamp = Math.max(Date.now() + tab, stamp + .001));
			queueMicrotask(flush);
		}
		n?.c?.forEach((x, s) => changed(p + '/' + s, x));
	};
	// peek is look for a path that may be in what is a file now.
	const peek = (p) => {
		try {
			return look(p);
		} catch {}
	};
	// store is the database's, or nothing: the browser may have closed it, with
	// the site's data or on its own, and it is opened again.
	const store = (...a) => {
		try {
			return db.transaction('f', ...a).objectStore('f');
		} catch {
			open(db = 0);
		}
	};
	// flush sends what changed. A file is written whole, so a large one that
	// changes all the time waits for its turn (10 MB a second), and all of
	// them for a slow database; not when the page may be ending or the program
	// asked for the disk (strict). A page that nobody sees may end without a
	// word: a file waits there only while a former write of it is on its way, a
	// small one a tenth of a second at most. A file with a new name goes with the
	// change that takes out the old one.
	const flush = () => {
		const at = Date.now(), hidden = document.hidden;
		const paths = new Map([...dirty].filter(([p]) => strict || !(peek(p)?.next > at + (hidden && 10) && (!hidden || sending.has(p)))));
		if (paths.size < dirty.size) timer ||= setTimeout(() => flush(timer = 0), 99);
		if (!db || !paths.size || !strict && !hidden && busy > 3) return;
		const all = store('readwrite', { durability: strict || 'default' });
		if (!all) return;
		const tx = all.transaction;
		strict = 0;
		busy++;
		const end = (lost) => {
			busy--;
			paths.forEach((v, p) => {
				if (sending.get(p) != v) return;
				sending.delete(p);
				if (lost) dirty.has(p) || dirty.set(p, v);
			});
		};
		tx.oncomplete = () => {
			end();
			tabs?.postMessage(paths);
			// There is some, also for a browser that does not say how much.
			room ||= 1e15;
			navigator.storage?.estimate?.().then((e) => room = e.quota - e.usage, () => {});
			flush();
		};
		tx.onabort = () => {
			// Full, most likely: the next write that needs room says so.
			end(1);
			console.error('tela: not kept:', tx.error);
			room = 0;
		};
		try {
			paths.forEach((v, p) => {
				const n = peek(p);
				dirty.delete(p);
				sending.set(p, v);
				all.delete(pieces(p));
				if (!n) return all.delete(p);
				n.next = at + n.n * busy / 1e4;
				all.put({ m: n.m, t: n.t, n: n.n, v: n.v = v }, p);
				for (let i = 0; i < n.n; i += PIECE) all.put(n.d.slice(i, Math.min(n.n, i + PIECE)), [p, i]);
			});
			tx.commit?.();
		} catch {
			tx.abort();
		}
	};
	// pull reads what the database has and this tab does not: the paths another
	// tab says it changed, and when, or whatever differs. A file keeps its
	// node, and with it the descriptors the program has open.
	const pull = (paths, done) => {
		const all = store(), got = [];
		if (!all) return;
		const get = (v, p) => all.get(p).onsuccess = (e) => {
			const r = e.target.result, f = [p, r];
			// A later change is above every version seen, whatever the clock.
			if (r?.v > stamp) stamp = r.v;
			if (peek(p)?.v == r?.v) return;
			got.push(f);
			all.getAll(pieces(p)).onsuccess = (e) => f[2] = e.target.result;
		};
		const walk = (n, p) => n.c?.forEach((x, s) => {
			walk(x, s = p + '/' + s);
			if (x.v && kept(s)) get(0, s);
		});
		if (paths) paths.forEach(get);
		else {
			walk(root, '');
			all.getAllKeys(IDBKeyRange.upperBound('0')).onsuccess = (e) => e.target.result.forEach((p) => peek(p)?.v || get(0, p));
		}
		const take = ([p, r, parts]) => {
			// The last one to write a file has it: this tab, if it did after.
			if (sending.has(p) || dirty.get(p) > (r?.v || paths?.get(p) || 0)) return;
			// A tab that waited its turn wrote over this newer one: again.
			if (peek(p)?.v > r?.v) return changed(p);
			dirty.delete(p);
			try {
				let n = look(p);
				if (n?.c?.size && !(r?.m & DIR)) fail();
				if (r) {
					if (!n || !n.c == !!(r.m & DIR)) n = node(r.m);
					Object.assign(n, r, { d: new Uint8Array(r.n) });
					parts.forEach((d, i) => n.d.set(d, i * PIECE));
					put(p, n);
				} else if (n) drop(p);
			} catch {
				// This tab has something in the folder that went, or a file
				// where the other has a folder: that stays, and is written.
				changed(p);
			}
			tell(p);
		};
		all.transaction.oncomplete = () => {
			// What went goes first, a folder after what is in it.
			got.sort(([a], [b]) => a < b ? 1 : -1).forEach((f) => f[1] || take(f));
			got.reverse().forEach((f) => f[1] && take(f));
			done?.();
		};
	};
	const open = () => ready = new Promise((ok) => {
		const name = 'files:' + new URL('.', document.baseURI);
		if (window.BroadcastChannel) (tabs ||= new BroadcastChannel(name)).onmessage = (e) => ready.then(() => db && pull(e.data));
		const q = indexedDB.open(name);
		q.onupgradeneeded = () => q.result.createObjectStore('f');
		// It was open before, and does not open while the browser deletes it, for
		// one. After a second of that there is no room: a write says so.
		q.onerror = () => ok(db == 0 && setTimeout(open, 99, room /= 99));
		q.onsuccess = () => {
			db = q.result;
			db.onclose = () => open(db = 0);
			room = 1e15;
			// The program may have started without them, and written its own.
			pull(null, ok);
			flush();
		};
		// A browser that does not answer: the program starts without its files,
		// and has them, and keeps its own, if it ever does.
		setTimeout(ok, 3e3);
	// No storage here.
	}).catch(() => {});
	// A page that was put away heard nothing, and one that was killed said
	// nothing: the files are compared when the user comes back to this one.
	const show = (e) => {
		if (!document.hidden && e.type != 'pagehide') return db && pull();
		// The browser may drop what is on its way with the page, but not what
		// the page sends as it goes.
		sending.forEach((v, p) => dirty.has(p) || dirty.set(p, v));
		strict ||= 'default';
		flush();
		// And once more, large or not: the program may write now too.
		strict ||= 'default';
	};
	for (const e of ['pagehide', 'pageshow', 'focus', 'visibilitychange']) addEventListener(e, show);

	// slice reads a part of a Blob now, which only this old request does.
	const slice = (b, from, to) => {
		const url = URL.createObjectURL(b.slice(from, to)), r = new XMLHttpRequest();
		try {
			r.open('GET', url, false);
			r.overrideMimeType('text/plain; charset=x-user-defined');
			r.send();
		} catch {
			// The file changed or is gone.
			fail('EIO');
		} finally {
			URL.revokeObjectURL(url);
		}
		const s = r.responseText, d = new Uint8Array(s.length);
		for (let i = 0; i < d.length; i++) d[i] = s.charCodeAt(i);
		return d;
	};
	// whole takes a file of the user's into memory, or its first bytes: it is
	// the program's from there. One too large for a string comes short.
	const whole = (n, to = n.n) => {
		if (n.b) n.d = slice(n.b, 0, to);
		if (n.b && n.d.length < Math.min(n.n, to)) fail('EIO');
		n.b = n.ro = 0;
	};
	const size = (n, to) => {
		whole(n, to);
		if (to > n.n) {
			if (to - n.n > room) {
				flush();
				fail('ENOSPC');
			}
			room -= to - n.n;
		}
		if (to > n.d.length) {
			const d = new Uint8Array(Math.max(to, to > n.n ? 2 * n.n : 0));
			d.set(n.d);
			n.d = d;
		} else if (to < n.n) n.d = n.d.slice(0, to);
		n.n = to;
		n.t = Date.now();
	};

	// send gives the user a file, as a download.
	const send = (name, d) => {
		const a = document.createElement('a');
		a.href = URL.createObjectURL(new Blob([d]));
		a.download = name;
		a.click();
		setTimeout(() => URL.revokeObjectURL(a.href), 6e4);
	};
	// mount makes a folder with files of the user's, as [path, File]. Its out
	// has, by name, what takes a file there once the program closes it
	// written: a file that was opened is a download then. What is deeper is
	// a folder the page can only read.
	let mounts = 0;
	const mount = (files, out = {}) => {
		const dir = '/files/' + ++mounts, top = node(DIR | 0o700);
		put(dir, top);
		for (const [p, f] of files) {
			put(dir + '/' + p, Object.assign(node(FILE | 0o600, f.lastModified), { b: f, n: f.size }));
			out[p] = send;
		}
		const lock = (n) => n.c?.forEach((x) => lock(x, x.ro = 1));
		lock(top);
		top.out = out;
		return dir;
	};
	// save makes the path of a file to write: to a FileSystemFileHandle, or
	// a download with the name to.
	const save = (to) => {
		const name = to.name || to;
		let last = Promise.resolve();
		return mount([], { [name]: to.name ? (_, d) => last = last.then(async () => {
			const w = await to.createWritable();
			await w.write(d);
			await w.close();
		}).catch((e) => console.error('tela: not kept:', e, name)) : send }) + '/' + name;
	};
	const written = (p) => {
		const [dir, name] = at(p), n = dir.c.get(name);
		if (n && dir.out) {
			whole(n);
			dir.out[name]?.(name, n.d.slice(0, n.n));
		}
	};

	const fds = new Map();
	let last = 2;
	const fd = (i) => fds.get(i) || fail('EBADF');
	const stat = (n) => ({
		dev: 1, ino: n.i, mode: n.m, nlink: 1, uid: 0, gid: 0, rdev: 0, size: n.n, blksize: 4096, blocks: Math.ceil(n.n / 512),
		atimeMs: n.t, mtimeMs: n.t, ctimeMs: n.t, isDirectory: () => !!n.c,
	});
	const make = (p, m) => {
		const [dir, name, q] = own(p), n = node(m);
		dir.c.set(name, n);
		changed(q);
		return n;
	};
	const wrote = (f) => {
		f.new = 1;
		if (peek(f.p) == f.n) changed(f.p);
	};
	const calls = {
		open(p, flags, mode) {
			let n = look(p);
			if (n && flags & 128) fail('EEXIST');
			n ||= flags & 64 ? make(p, FILE | mode & 0o777) : fail('ENOENT');
			const w = flags & 3;
			if (n.c ? w : flags & 65536) fail(w ? 'EISDIR' : 'ENOTDIR');
			if (w) own(p);
			const f = { n, w, p: full(p), at: 0, end: flags & 1024 };
			if (w && flags & 512 && n.n) {
				n.b = 0;
				size(n, 0);
				wrote(f);
			}
			fds.set(++last, f);
			return last;
		},
		close(i) {
			const f = fd(i);
			fds.delete(i);
			if (f.new) written(f.p);
		},
		read(i, buf, off, len, pos) {
			// No standard input.
			if (!i) return 0;
			const f = fd(i), n = f.n, from = pos ?? f.at;
			if (n.c) fail('EISDIR');
			if (f.w == 1) fail('EBADF');
			len = Math.max(0, Math.min(len, n.n - from));
			if (n.b && len) {
				// A large file is read in pieces, as the program asks for it.
				if (!(from >= f.from && f.part.length >= from - f.from + len)) {
					f.part = slice(n.b, from, from + Math.max(len, 1 << 19));
					f.from = from;
				}
				buf.set(f.part.subarray(from - f.from, from - f.from + len), off);
			} else buf.set(n.d.subarray(from, from + len), off);
			if (pos == null) f.at += len;
			return len;
		},
		write(i, buf, off, len, pos) {
			if (i && i < 3) return fs.writeSync(i, buf);
			const f = fd(i), n = f.n;
			if (!f.w) fail('EBADF');
			const to = f.end ? n.n : pos ?? f.at;
			size(n, Math.max(n.n, to + len));
			n.d.set(buf.subarray(off, off + len), to);
			if (pos == null) f.at = to + len;
			wrote(f);
			return len;
		},
		fstat: (i) => stat(i > 2 ? fd(i).n : { m: 0o20600, i: 0, n: 0, t: 0 }),
		stat: (p) => stat(find(p)),
		// What comes in the same turn, such as the rename that puts a new file in
		// the place of the old, goes in the same transaction: both or none.
		fsync() {
			strict = 'strict';
		},
		ftruncate(i, to) {
			const f = fd(i);
			size(f.n, to);
			wrote(f);
		},
		truncate(p, to) {
			size(find(p), to);
			changed(full(p));
			written(p);
		},
		mkdir(p, mode) {
			look(p) ? fail('EEXIST') : make(p, DIR | mode & 0o777);
		},
		readdir: (p) => [...(find(p).c || fail('ENOTDIR')).keys()],
		unlink(p) {
			if (find(p).c) fail('EISDIR');
			changed(drop(p));
		},
		rmdir(p) {
			const n = find(p);
			if (!n.c) fail('ENOTDIR');
			if (n.c.size) fail('ENOTEMPTY');
			changed(drop(p));
		},
		rename(a, b) {
			const n = find(a), old = look(b), p = own(a)[2], q = own(b)[2];
			if (p == q) return;
			if (n.c && (q + '/').startsWith(p + '/')) fail('EINVAL');
			if (old?.c && !n.c) fail('EISDIR');
			if (old && !old.c && n.c) fail('ENOTDIR');
			if (old?.c?.size) fail('ENOTEMPTY');
			// First what may fail: a file of the user's that is gone.
			changed(q, n);
			changed(p, n);
			drop(p);
			put(q, n);
			fds.forEach((f) => f.n == n && (f.p = q));
			if (!n.c) written(q);
		},
		chmod(p, mode) {
			find(p).m ^= (find(p).m ^ mode) & 0o777;
			changed(full(p));
		},
		fchmod: (i, m) => calls.chmod(fd(i).p, m),
		utimes(p, a, t) {
			find(p).t = t * 1e3;
			changed(full(p));
		},
	};
	calls.lstat = calls.stat;
	for (const k in calls) {
		fs[k] = (...a) => {
			const done = a.pop();
			let v, e = null;
			try {
				v = calls[k](...a);
			} catch (x) {
				e = { code: x.code || 'EIO' };
			}
			done(e, v);
		};
	}
	fs.constants = { O_WRONLY: 1, O_RDWR: 2, O_CREAT: 64, O_EXCL: 128, O_TRUNC: 512, O_APPEND: 1024, O_DIRECTORY: 65536 };
	path.resolve = full;
	process.cwd = () => cwd;
	process.chdir = (p) => find(p).c ? cwd = full(p) : fail('ENOTDIR');
	put('/tmp', node(DIR | 0o777));
	put(home, node(DIR | 0o700));
	return { env: { HOME: home, PWD: home }, open, mount, save, send, watchers };
})();
