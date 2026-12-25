package watch

import (
	"io/fs"
	"path/filepath"
	"time"
)

// poller is the fallback: it walks the trees every PollInterval and
// compares each file's size, times and mode with the previous walk. A save
// that keeps the size and puts back the modification time moves the change
// time, which is compared where the system tells it (listings). The inode is
// not compared: a remote file system may give a file another one at each
// look.
type poller struct {
	w     *Watcher
	stop  chan struct{}
	done  chan struct{}
	roots chan rootsReq
}

type rootsReq struct {
	roots []string
	ack   chan struct{}
}

type stamp struct {
	size int64
	mod  time.Time
	mode fs.FileMode
	// change is the time of the last change of the inode (listings).
	change int64
}

func stampOf(fi fs.FileInfo) stamp {
	return stamp{fi.Size(), fi.ModTime(), fi.Mode(), changeTime(fi)}
}

// stamp is stampOf of the file at path, with what only the listing of its
// directory tells.
func (l *listings) stamp(path string, fi fs.FileInfo) stamp {
	s := stampOf(fi)
	s.change = l.changeTime(path, fi)
	return s
}

func newPoller(w *Watcher) *poller {
	p := &poller{w: w, stop: make(chan struct{}), done: make(chan struct{}), roots: make(chan rootsReq)}
	go p.loop()
	return p
}

// setRoots replaces the trees; it returns once the new baseline is taken,
// so that a change made afterwards is seen.
func (p *poller) setRoots(roots []string) error {
	ack := make(chan struct{})
	select {
	case p.roots <- rootsReq{roots, ack}:
		<-ack
	case <-p.done:
	}
	return nil
}

func (p *poller) close() error {
	close(p.stop)
	<-p.done
	return nil
}

// snapshot walks the trees.
func (p *poller) snapshot(roots []string) (map[string]stamp, map[string]bool) {
	files, dirs := map[string]stamp{}, map[string]bool{}
	var l listings
	for _, r := range roots {
		if p.w.opts.Flat {
			// The root's entries, its subdirectories by name only.
			dirs[r] = true
			ents, _ := readDir(r)
			for _, e := range ents {
				path := filepath.Join(r, e.Name())
				if e.IsDir() {
					dirs[path] = true
				} else if fi, err := e.Info(); err == nil {
					files[path] = l.stamp(path, fi)
				}
			}
			continue
		}
		p.w.walk(r, func(path string) error { dirs[path] = true; return nil }, func(path string, d fs.DirEntry) {
			if fi, err := d.Info(); err == nil {
				files[path] = l.stamp(path, fi)
			}
		})
	}
	return files, dirs
}

func (p *poller) loop() {
	defer close(p.done)
	var roots []string
	files, dirs := p.snapshot(nil)
	t := time.NewTicker(p.w.opts.PollInterval)
	defer t.Stop()
	for {
		select {
		case <-p.stop:
			return
		case r := <-p.roots:
			// The new walk is the baseline of the new roots, but a change
			// made since the last walk under a root that stays is still
			// reported: tela dev adds a root (the assets directory, the
			// dependencies found after a build) right when a save may come.
			old := roots
			roots = r.roots
			nf, nd := p.snapshot(roots)
			kept := func(path string) bool { return under(path, old) && under(path, roots) }
			p.compare(files, dirs, nf, nd, kept)
			files, dirs = nf, nd
			close(r.ack)
			continue
		case <-t.C:
		}
		nf, nd := p.snapshot(roots)
		p.compare(files, dirs, nf, nd, func(string) bool { return true })
		files, dirs = nf, nd
	}
}

// compare reports the differences between two walks, for the paths keep
// accepts.
func (p *poller) compare(files map[string]stamp, dirs map[string]bool, nf map[string]stamp, nd map[string]bool, keep func(string) bool) {
	for path, s := range nf {
		if old, ok := files[path]; (!ok || old != s) && keep(path) {
			p.w.changed(path, false)
		}
	}
	for path := range files {
		if _, ok := nf[path]; !ok && keep(path) {
			p.w.changed(path, false)
		}
	}
	for path := range dirs {
		if !nd[path] && keep(path) {
			p.w.changed(path, true)
		}
	}
	if p.w.opts.Flat {
		for path := range nd {
			if !dirs[path] && keep(path) {
				p.w.newDir(path)
			}
		}
	}
}

// under reports whether path is within one of roots.
func under(path string, roots []string) bool {
	for _, r := range roots {
		if Within(path, r) {
			return true
		}
	}
	return false
}
