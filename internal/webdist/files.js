// The files of a Tela app in a page (ADR-353): Node's fs, which Go's os
// package calls, over a tree in memory that IndexedDB keeps. It is loaded
// before the program starts, and written a moment after each change. Every
// call answers before it returns: the program may read a file inside a
// handler of the browser's, which cannot wait.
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
	const inside = (dir) => dir.ro && fail('EROFS');

	// What changed, for the database, the other tabs and the watchers. The
	// folders of /tmp and /files end with the page. dirty is what the database
	// lacks, from before it answered too, and none of it is read from there.
	let db, tabs, timer, wait = 100, leaving;
	let room = Infinity; // the bytes the browser still gives
	const dirty = new Set(), watchers = new Set();
	let changes = [];
	const tell = (p) => {
		if (watchers.size && changes.push(p) == 1) queueMicrotask(() => {
			for (const c of changes.splice(0)) watchers.forEach((f) => f(c));
		});
	};
	const later = () => {
		if (leaving) queueMicrotask(flush);
		else timer ||= setTimeout(flush, wait);
	};
	const changed = (p, n) => {
		tell(p);
		if (!/^\/(tmp|files)\b/.test(p)) {
			dirty.add(p);
			if (db) later();
		}
		n?.c?.forEach((x, s) => changed(p + '/' + s, x));
	};
	const ask = () => navigator.storage?.estimate?.().then((e) => room = e.quota - e.usage, () => {});
	const flush = () => {
		clearTimeout(timer);
		timer = 0;
		if (!db || !dirty.size) return;
		const paths = [...dirty];
		dirty.clear();
		let bytes = 0;
		const lost = (e) => {
			// Full, most likely: the next write that needs room says so.
			console.error('tela: the files were not kept:', e);
			paths.forEach((p) => dirty.add(p));
			room = 0;
		};
		try {
			const tx = db.transaction('f', 'readwrite'), all = tx.objectStore('f');
			for (const p of paths) {
				let n;
				try {
					n = look(p);
				} catch {} // in what is a file now
				if (n) all.put({ m: n.m, t: n.t, d: n.d?.slice(0, n.n) }, p);
				else all.delete(p);
				bytes += n?.n || 0;
			}
			tx.oncomplete = () => {
				tabs?.postMessage(paths);
				ask();
			};
			tx.onabort = () => lost(tx.error);
			tx.commit?.();
		} catch (e) {
			lost(e);
		}
		wait = Math.max(100, bytes / 1e4); // a large file is not written at each line
	};
	const load = (p, r) => {
		const n = Object.assign(look(p) || node(r.m), { m: r.m, t: r.t });
		if (r.d) Object.assign(n, { d: r.d, n: r.d.length });
		put(p, n);
	};
	// Another tab wrote these: what the database has is the truth, but for
	// what this tab has yet to write, which will be.
	const news = ({ data }) => {
		const all = db.transaction('f').objectStore('f');
		for (const p of data) all.get(p).onsuccess = (e) => {
			if (dirty.has(p)) return;
			if (e.target.result) load(p, e.target.result);
			else if (look(p)) {
				const [dir, name] = at(p);
				dir.c.delete(name);
			}
			tell(p);
		};
	};
	let ready;
	const open = () => ready = new Promise((ok) => {
		const name = 'tela:' + new URL('.', document.baseURI).pathname;
		if (window.BroadcastChannel) (tabs = new BroadcastChannel(name)).onmessage = (e) => ready.then(() => db && news(e));
		const q = indexedDB.open(name, 1);
		q.onupgradeneeded = () => q.result.createObjectStore('f');
		q.onerror = ok;
		q.onsuccess = () => {
			const all = q.result.transaction('f').objectStore('f'), keys = all.getAllKeys(), vals = all.getAll();
			vals.onerror = ok;
			vals.onsuccess = () => {
				keys.result.forEach((p, i) => {
					if (dirty.has(p)) return;
					try {
						load(p, vals.result[i]);
						tell(p); // the program may have started without it
					} catch {
						dirty.add(p); // in what is a file since: it goes
					}
				});
				db = q.result;
				ask();
				ok();
				if (dirty.size) later();
			};
		};
		// A browser that does not answer: the program starts without its files,
		// and has them, and keeps its own, if it ever does.
		setTimeout(ok, 3000);
	}).catch(() => {}); // no storage here
	addEventListener('pagehide', () => { leaving = 1; flush(); });
	addEventListener('pageshow', () => leaving = 0);
	document.addEventListener('visibilitychange', () => { (leaving = document.hidden) && flush(); });

	// slice reads a part of a Blob now, which only this old request does.
	const slice = (b, from, to) => {
		const url = URL.createObjectURL(b.slice(from, to)), r = new XMLHttpRequest();
		try {
			r.open('GET', url, false);
			r.overrideMimeType('text/plain; charset=x-user-defined');
			r.send();
		} catch {
			fail('EIO'); // the file changed or is gone
		} finally {
			URL.revokeObjectURL(url);
		}
		const s = r.responseText, d = new Uint8Array(s.length);
		for (let i = 0; i < d.length; i++) d[i] = s.charCodeAt(i);
		return d;
	};
	const size = (n, to) => {
		if (n.b) {
			n.d = slice(n.b, 0, Math.min(n.n, to));
			n.b = 0;
		}
		if (to > n.n) {
			if (to - n.n > room) {
				later();
				fail('ENOSPC');
			}
			room -= to - n.n;
		}
		if (to > n.d.length) {
			const d = new Uint8Array(Math.max(to, to > n.n && n.n ? 2 * n.n : 0));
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
		const lock = (n) => n.c?.forEach((x) => {
			x.ro = 1;
			lock(x);
		});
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
		}).catch((e) => console.error('tela: ' + name + ' was not saved:', e)) : send }) + '/' + name;
	};
	const written = (p) => {
		const [dir, name] = at(p), n = dir.c.get(name);
		if (n) dir.out?.[name]?.(name, n.d.slice(0, n.n));
	};

	const fds = new Map();
	let last = 2;
	const fd = (i) => fds.get(i) || fail('EBADF');
	const stat = (n) => ({
		dev: 1, ino: n.i, mode: n.m, nlink: 1, uid: 0, gid: 0, rdev: 0, size: n.n, blksize: 4096, blocks: Math.ceil(n.n / 512),
		atimeMs: n.t, mtimeMs: n.t, ctimeMs: n.t, isDirectory: () => !!n.c,
	});
	const calls = {
		open(p, flags, mode) {
			let n = look(p);
			if (n && flags & 128) fail('EEXIST');
			if (!n) {
				if (!(flags & 64)) fail('ENOENT');
				const [dir, name, q] = at(p);
				inside(dir);
				dir.c.set(name, n = node(FILE | mode & 0o777));
				changed(q);
			}
			const w = flags & 3;
			if (n.c ? w : flags & 65536) fail(w ? 'EISDIR' : 'ENOTDIR');
			if (w) inside(at(p)[0]);
			const f = { n, w, p: full(p), at: 0, end: flags & 1024 };
			if (w && flags & 512 && n.n) {
				n.b = 0;
				size(n, 0);
				changed(f.p);
				f.new = 1;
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
			if (!i) return 0; // no standard input
			const f = fd(i), n = f.n, from = pos ?? f.at;
			if (n.c) fail('EISDIR');
			if (f.w == 1) fail('EBADF');
			len = Math.max(0, Math.min(len, n.n - from));
			if (n.b && len) {
				// A large file is read in pieces, as the program asks for it.
				if (!(from >= f.from && from + len <= f.from + f.part.length)) {
					f.part = slice(n.b, from, from + Math.max(len, 1 << 19));
					f.from = from;
				}
				buf.set(f.part.subarray(from - f.from, from - f.from + len), off);
			} else buf.set(n.d.subarray(from, from + len), off);
			if (pos == null) f.at += len;
			return len;
		},
		write(i, buf, off, len, pos) {
			if (i == 1 || i == 2) return fs.writeSync(i, buf);
			const f = fd(i), n = f.n;
			if (!f.w) fail('EBADF');
			const to = f.end ? n.n : pos ?? f.at;
			size(n, Math.max(n.n, to + len));
			n.d.set(buf.subarray(off, off + len), to);
			if (pos == null) f.at = to + len;
			f.new = 1;
			if (look(f.p) == n) changed(f.p);
			return len;
		},
		fstat: (i) => stat(i > 2 ? fd(i).n : { m: 0o20600, i: 0, n: 0, t: 0 }),
		stat: (p) => stat(find(p)),
		fsync: flush,
		ftruncate(i, to) {
			const f = fd(i);
			size(f.n, to);
			f.new = 1;
			if (look(f.p) == f.n) changed(f.p);
		},
		truncate(p, to) {
			size(find(p), to);
			changed(full(p));
			written(p);
		},
		mkdir(p, mode) {
			if (look(p)) fail('EEXIST');
			const [dir, name, q] = at(p);
			inside(dir);
			dir.c.set(name, node(DIR | mode & 0o777));
			changed(q);
		},
		readdir: (p) => [...(find(p).c || fail('ENOTDIR')).keys()],
		unlink(p) {
			const [dir, name, q] = at(p);
			inside(dir);
			if (find(p).c) fail('EISDIR');
			dir.c.delete(name);
			changed(q);
		},
		rmdir(p) {
			const [dir, name, q] = at(p), n = find(p);
			inside(dir);
			if (!n.c) fail('ENOTDIR');
			if (n.c.size) fail('ENOTEMPTY');
			dir.c.delete(name);
			changed(q);
		},
		rename(a, b) {
			const n = find(a), old = look(b), [from, x, p] = at(a), [to, y, q] = at(b);
			inside(from);
			inside(to);
			if (p == q) return;
			if (n.c && (q + '/').startsWith(p + '/')) fail('EINVAL');
			if (old) {
				if (old.c && !n.c) fail('EISDIR');
				if (n.c && !old.c) fail('ENOTDIR');
				if (old.c?.size) fail('ENOTEMPTY');
			}
			changed(p, n); // the old paths
			from.c.delete(x);
			to.c.set(y, n);
			changed(q, n);
			fds.forEach((f) => { if (f.n == n) f.p = q; });
			if (!n.c) written(q);
		},
		chmod(p, mode) {
			const n = find(p);
			n.m = n.m & ~0o777 | mode & 0o777;
			changed(full(p));
		},
		fchmod: (i, mode) => calls.chmod(fd(i).p, mode),
		utimes(p, a, t) {
			find(p).t = t * 1000;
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
				e = x.code ? x : { code: 'EIO' };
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
