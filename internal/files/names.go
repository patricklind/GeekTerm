package files

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"sync"
	"time"

	"github.com/pkg/sftp"
)

const (
	packetName = 104 // SSH_FXP_NAME
	leastName  = 12  // bytes of a file in such a packet
	costOfName = 200 // about what a file takes in memory, besides what follows
	costOfByte = 4   // as short attributes take more room than they do on their way
)

// maxNames is about how much memory one list of a folder may take. It is room
// for some hundred thousand files.
var maxNames int64 = 128 << 20

var errManyNames = errors.New("the folder has too many files to list")

// nameMeter passes on what an SFTP server sends, and counts what is lists of
// files. The library collects such a list until the server says that it has
// ended. Read is called by one goroutine only.
type nameMeter struct {
	r    io.Reader
	head []byte // of a packet: length and kind, and for a list also id and count
	left int64  // of the packet
	list bool   // it is a list

	mu    sync.Mutex
	limit map[*budget]bool
}

type budget struct {
	left int64
	stop context.CancelCauseFunc
}

func (n *nameMeter) Read(p []byte) (int, error) {
	k, err := n.r.Read(p)
	sum := int64(0)
	for b := p[:k]; len(b) > 0; {
		if n.left == 0 {
			want := 5
			if len(n.head) >= 5 {
				want = 13
			}
			i := min(want-len(n.head), len(b))
			if n.head, b = append(n.head, b[:i]...), b[i:]; len(n.head) < want {
				continue
			}
			size := int64(binary.BigEndian.Uint32(n.head)) - 1
			n.list = n.head[4] == packetName
			if n.list && want == 5 && size >= 8 {
				continue // for its id and count
			}
			if want == 13 {
				size -= 8
				sum += costOfName * min(int64(binary.BigEndian.Uint32(n.head[9:])), size/leastName)
			}
			n.left, n.head = max(0, size), n.head[:0]
			continue
		}
		i := min(n.left, int64(len(b)))
		if n.list {
			sum += costOfByte * i
		}
		n.left, b = n.left-i, b[i:]
	}
	if sum > 0 {
		n.charge(sum)
	}
	return k, err
}

// charge shares what has come among the lists that are being read, as it is
// not known here which it is for. Together they get no more than their sum.
func (n *nameMeter) charge(sum int64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for x := range n.limit {
		if x.left -= sum / int64(len(n.limit)); x.left < 0 {
			x.stop(errManyNames)
		}
	}
}

// readDir lists a folder, and gives up on a list that does not end.
func (m *Manager) readDir(ctx context.Context, c *sftp.Client, p string) ([]fs.FileInfo, error) {
	x, ok := m.names.Load(c)
	if !ok {
		return nil, errLost
	}
	n := x.(*nameMeter)
	ctx, done := context.WithTimeoutCause(ctx, m.limit(), errSilent)
	defer done()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	b := &budget{left: maxNames, stop: stop}
	n.mu.Lock()
	if n.limit == nil {
		n.limit = map[*budget]bool{}
	}
	n.limit[b] = true
	n.mu.Unlock()
	type result struct {
		l   []fs.FileInfo
		err error
	}
	ch := make(chan result, 1)
	go func() {
		l, err := c.ReadDirContext(ctx, p)
		n.mu.Lock()
		delete(n.limit, b)
		n.mu.Unlock()
		ch <- result{l, err}
	}()
	select {
	case r := <-ch:
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		return r.l, r.err
	case <-ctx.Done():
	}
	// What comes now is not to be shared with a list that has ended.
	n.mu.Lock()
	delete(n.limit, b)
	n.mu.Unlock()
	grace := m.limit()
	if errors.Is(context.Cause(ctx), errManyNames) {
		grace = min(grace, 5*time.Second)
	}
	// It still has to close the folder, and holds all that has come until the
	// server answers. One that does not is given up altogether.
	go func() {
		h := time.NewTimer(grace)
		defer h.Stop()
		select {
		case <-ch:
		case <-h.C:
			c.Close()
		}
	}()
	return nil, context.Cause(ctx)
}
