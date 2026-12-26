package ffmpeg

import (
	"fmt"
	"io"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/video/planes"
)

const (
	// maxFrame bounds a picture: 8K in 10 bits is half.
	maxFrame = 200 << 20
	// working is how long it may take to make something of what it has read. Then it wants
	// more: a stream may keep more pictures than it says, or be damaged.
	working = 100 * time.Millisecond
)

// limit is how long the program may do nothing before it is taken for stuck.
var limit = 10 * time.Second

// output is a picture, or the samples of a packet.
type output struct {
	at            int64
	data          []byte // of the process' pool
	width, height int    // that of the first picture, and of the others but for -noautoscale
}

// process is a running program. A goroutine writes what it is given and another reads
// what it makes, so neither pipe waits for the other.
type process struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	out   io.Closer
	says  tail
	pool  *planes.Pool
	extra int           // how many more packets than expected it was given for one output
	write chan struct{} // there is something to write
	wake  chan struct{} // there is something to take
	done  chan struct{} // the process ended

	mu             sync.Mutex
	queue          []byte // not written yet
	writing        bool   // what was before the queue
	ended          bool   // nothing comes after the queue
	ready          []output
	from           int64 // what is before this time is dropped
	err            error // of the reader, io.EOF at the end
	closed         bool
	came           bool // some output
	rate, channels int  // of the sound that came
}

// start runs the program. Its outputs are of the pool.
func (p *program) start(args []string, header []byte, pool *planes.Pool) (*process, error) {
	s := &process{cmd: exec.Command(p.path, args...), pool: pool,
		write: make(chan struct{}, 1), wake: make(chan struct{}, 1), done: make(chan struct{})}
	s.cmd.Env, s.cmd.Stderr = p.env, &s.says
	in, err := s.cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := s.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	s.in, s.out = in, out
	widen(out)
	if err := s.cmd.Start(); err != nil {
		return nil, err
	}
	reading := make(chan struct{})
	go s.writer(header)
	go func() {
		defer close(reading)
		s.reader(out)
	}()
	go func() {
		<-reading
		s.cmd.Wait()
		close(s.done)
	}()
	return s, nil
}

func poke(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

func (s *process) writer(b []byte) {
	defer s.in.Close()
	for {
		if _, err := s.in.Write(b); err != nil {
			return // the reader finds that it ended
		}
		for {
			s.mu.Lock()
			b, s.queue = s.queue, b[:0]
			s.writing = len(b) > 0
			end := s.ended && !s.writing || s.closed
			s.mu.Unlock()
			if end {
				return
			}
			if len(b) > 0 {
				break
			}
			<-s.write
		}
	}
}

func (s *process) reader(out io.Reader) {
	n := newNUT(out)
	for {
		o, err := s.read(n)
		s.mu.Lock()
		if s.closed {
			err = io.EOF
		}
		s.came = s.came || err == nil
		switch {
		case err != nil:
			s.err = err
		case o.at >= s.from:
			s.ready = append(s.ready, o)
			s.rate, s.channels = n.rate, n.channels
		default:
			s.pool.Put(o.data)
		}
		s.mu.Unlock()
		poke(s.wake)
		if err != nil {
			return
		}
	}
}

func (s *process) read(n *nut) (o output, err error) {
	size, at, head, err := n.next()
	if err != nil {
		return o, err
	}
	o = output{at, s.pool.Get(size), n.width, n.height}
	copy(o.data, head)
	_, err = io.ReadFull(n.r, o.data[len(head):])
	return o, unexpected(err)
}

// send gives it a packet, or the parts of one.
func (s *process) send(at int64, key bool, parts ...[]byte) {
	s.mu.Lock()
	s.queue = cluster(s.queue, at, key, parts...)
	s.mu.Unlock()
	poke(s.write)
}

// take returns what there is, waiting until there is something if wait says so.
func (s *process) take(wait time.Duration) ([]output, error) {
	var t *time.Timer
	for {
		s.mu.Lock()
		ready, err := s.ready, s.err
		s.ready = nil
		s.mu.Unlock()
		if len(ready) > 0 || err != nil || wait <= 0 {
			return ready, err
		}
		if t == nil {
			t = time.NewTimer(wait)
			defer t.Stop()
		}
		select {
		case <-s.wake:
		case <-t.C:
			wait = 0
		}
	}
}

// next returns what there is once it was given packets, of which so many wait for their
// output. It waits for one if they are more than those that the program keeps before the
// first, so that they do not pile up.
func (s *process) next(waiting, keeps int) ([]output, error) {
	if waiting <= keeps+s.extra {
		return s.take(0)
	}
	read := false
	for range limit / working {
		if o, err := s.take(working); len(o) > 0 || err != nil {
			return o, err
		}
		if read {
			s.extra = 2*s.extra + 4
			return nil, nil
		}
		s.mu.Lock()
		read = len(s.queue) == 0 && !s.writing && unread(s.in) == 0
		s.mu.Unlock()
	}
	return nil, errStuck
}

// end tells it that there are no more packets, and returns the rest.
func (s *process) end() ([]output, error) {
	s.mu.Lock()
	s.ended = true
	s.mu.Unlock()
	poke(s.write)
	var all []output
	for {
		o, err := s.take(limit)
		all = append(all, o...)
		if err == io.EOF {
			// A crash looks like the end, and so does a program that did not begin. Of
			// packets that were damaged it tells too, but that is no failure of its.
			select {
			case <-s.done:
				if c := s.cmd.ProcessState.ExitCode(); c == 0 || c > 0 && s.came {
					err = nil
				}
			case <-time.After(limit):
			}
			return all, err
		}
		if err == nil && len(o) == 0 {
			err = errStuck
		}
		if err != nil {
			return all, err
		}
	}
}

// skip leaves out what comes for before a time.
func (s *process) skip(from int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.from = from
	s.ready = slices.DeleteFunc(s.ready, func(o output) bool {
		if o.at < from {
			s.pool.Put(o.data)
		}
		return o.at < from
	})
}

// drop forgets what it was given, as far as it can, and what came of it, which is all
// before a time.
func (s *process) drop(from int64) {
	s.mu.Lock()
	s.queue = s.queue[:0]
	s.mu.Unlock()
	s.skip(from)
}

// failure closes it, which failed with err, and says why.
func (s *process) failure(err error) error {
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		select {
		case <-s.done:
		case <-time.After(time.Second):
		}
		err = errEnded
	}
	s.close()
	<-s.done
	if what := s.says.last(); what != "" {
		return fmt.Errorf("%w: %s", err, what)
	}
	return fmt.Errorf("%w: %v", err, s.cmd.ProcessState)
}

// close ends it, whatever it is doing. It may be a script, and what that one runs ends
// with its pipes.
func (s *process) close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	poke(s.write)
	s.cmd.Process.Kill()
	s.in.Close()
	s.out.Close()
}
