package direct

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/cloud"
)

const (
	maxNote  = 64 << 10          // of what is not a file
	maxLater = 4 * cloud.MaxBlob // of files whose computer is not known yet
	askMost  = 5 * time.Minute   // between questions to the network
	askWait  = time.Second
)

// A message is its length in four bytes, and then the message.

func send(w io.Writer, b []byte) error {
	if _, err := w.Write(binary.BigEndian.AppendUint32(nil, uint32(len(b)))); err != nil {
		return err
	}
	_, err := w.Write(b)
	return err
}

func receive(r io.Reader, most uint32) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(head[:])
	if size > most {
		return nil, errors.New("a message is too long")
	}
	// It grows with what comes, and not with what was promised.
	b, err := io.ReadAll(io.LimitReader(r, int64(size)))
	if err == nil && uint32(len(b)) < size {
		err = io.ErrUnexpectedEOF
	}
	return b, err
}

func sendNote(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return send(w, b)
}

func receiveNote(r io.Reader, v any) error {
	b, err := receive(r, maxNote)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

type have struct {
	Group string           `json:"group"`
	Files map[string]int64 `json:"files"` // by computer, how new
}

// exchange sends what the other one lacks, and gets what is lacking here. Both
// ends do the same. news tells whether anything came. device is the other one.
func (n *Node) exchange(c io.ReadWriter, f *cloud.Folder, device string) (news bool, err error) {
	mine := have{f.ID, map[string]int64{}}
	b := n.Book()
	heads := f.Heads()
	in := trusted(n.Device, b, heads)
	for d, h := range heads {
		if d == n.Device || in[d] {
			mine.Files[d] = h.Seq
		}
	}
	theirs := make(chan have, 1)
	var wrote error
	var wg sync.WaitGroup
	wg.Go(func() {
		if wrote = sendNote(c, mine); wrote != nil {
			return
		}
		t, ok := <-theirs
		if !ok {
			return
		}
		list := slices.Sorted(maps.Keys(mine.Files))
		list = slices.DeleteFunc(list, func(d string) bool { return t.Files[d] >= mine.Files[d] })
		// Its own first: that tells who the others are.
		slices.SortStableFunc(list, func(x, y string) int {
			if x == n.Device {
				return -1
			} else if y == n.Device {
				return 1
			}
			return 0
		})
		if wrote = sendNote(c, len(list)); wrote != nil {
			return
		}
		for _, d := range list {
			// It may have been removed meanwhile.
			if !trusted(n.Device, n.Book(), f.Heads())[device] {
				wrote = errStranger
				if c, ok := c.(io.Closer); ok {
					c.Close()
				}
				return
			}
			b, err := f.Blob(d)
			if err != nil {
				wrote = err
				return
			}
			if wrote = send(c, b); wrote != nil {
				return
			}
		}
	})
	err = func() error {
		defer close(theirs)
		var t have
		if err := receiveNote(c, &t); err != nil {
			return err
		}
		if t.Group != f.ID {
			return errors.New("the other computer takes part in another synchronisation")
		}
		theirs <- t
		var count int
		if err := receiveNote(c, &count); err != nil {
			return err
		}
		if count < 0 || count > cloud.MaxComputers {
			return errors.New("too many files")
		}
		var later [][]byte
		size := 0
		for range count {
			b, err := receive(c, cloud.MaxBlob)
			if err != nil {
				return err
			}
			taken, known, err := n.take(f, b)
			if err != nil {
				return err
			}
			news = news || taken
			if size += len(b); !known && size <= maxLater {
				later = append(later, b)
			}
		}
		// Somebody among those that came may have let it in.
		for again := true; again; {
			again = false
			for i := len(later) - 1; i >= 0; i-- {
				taken, known, err := n.take(f, later[i])
				if err != nil {
					return err
				}
				news, again = news || taken, again || known
				if known {
					later = slices.Delete(later, i, i+1)
				}
			}
		}
		return n.learn(f)
	}()
	if c, ok := c.(io.Closer); ok && err != nil {
		c.Close() // it may still be writing
	}
	wg.Wait()
	return news, errors.Join(err, wrote)
}

func (n *Node) take(f *cloud.Folder, b []byte) (taken, known bool, err error) {
	book := n.Book()
	heads := f.Heads()
	return f.Take(b, func(d string) bool { return d == n.Device || trusted(n.Device, book, heads)[d] })
}

// Round talks with every computer that can be reached. all is for when there is
// something new here, or the user asks; otherwise those that were just talked to
// are left alone.
func (n *Node) Round(ctx context.Context, all bool) (news bool) {
	n.mu.Lock()
	f, out := n.folder, n.book.Out
	n.mu.Unlock()
	if f == nil || out != "" {
		return false
	}
	// On another network it is all different.
	spots := fmt.Sprint(Addresses())
	n.mu.Lock()
	all = all || n.spots != spots
	n.spots = spots
	tried := maps.Clone(n.tried)
	n.mu.Unlock()
	type result struct {
		device string
		news   bool
		ok     bool
	}
	each := func(list map[string][]string) (left []string) {
		got := make(chan result, len(list))
		for d, addrs := range list {
			go func() {
				news, ok := n.visit(ctx, f, d, addrs)
				got <- result{d, news, ok}
			}()
		}
		for range len(list) {
			r := <-got
			news = news || r.news
			if !r.ok {
				left = append(left, r.device)
			}
		}
		return left
	}
	list := map[string][]string{}
	b, seen := n.Book(), n.Seen()
	n.mu.Lock()
	found := maps.Clone(n.found)
	n.mu.Unlock()
	for d, h := range n.Others() {
		if h.Left || h.Peer == nil || !all && (time.Since(time.UnixMilli(seen[d].At)) < 20*time.Second || tried[d].wait()) {
			continue
		}
		addrs := places(h.Peer.Addrs, h.Peer.Port)
		if a := found[d]; a != "" {
			addrs = append(addrs, a)
		}
		if a := b.Reach[d]; a != "" {
			addrs = append(addrs, a)
		}
		slices.Sort(addrs)
		list[d] = slices.Compact(addrs)
	}
	away := each(list)
	if len(away) == 0 || ctx.Err() != nil {
		return news
	}
	// They may have got another address. That is asked on the local network.
	n.mu.Lock()
	ask := all && time.Since(n.asked) > askWait*10 || time.Since(n.asked) > askMost
	if ask {
		n.asked = time.Now()
	}
	n.mu.Unlock()
	if ask {
		again := map[string][]string{}
		for d, a := range n.where(ctx, f.Key, away) {
			if !slices.Contains(list[d], a) {
				again[d] = []string{a}
			}
		}
		for d, a := range again {
			n.mu.Lock()
			n.found[d] = a[0]
			n.mu.Unlock()
		}
		each(again)
	}
	return news
}

// wait tells whether to leave one that did not answer alone for now. It calls
// here itself when it is back.
func (t try) wait() bool {
	return t.fails > 2 && time.Since(t.at) < min(most, time.Duration(t.fails-2)*time.Minute)
}

func (n *Node) visit(ctx context.Context, f *cloud.Folder, device string, addrs []string) (news, ok bool) {
	c, addr, err := n.connect(ctx, addrs, protoSync, device)
	if err == nil {
		defer c.Close()
		defer context.AfterFunc(ctx, func() { c.Close() })()
		news, err = n.exchange(c, f, device)
	}
	if err == nil {
		n.met(device, addr)
		return news, true
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	x := n.tried[device]
	n.tried[device] = try{time.Now(), x.fails + 1}
	s := n.seen[device]
	if was := s.Refused; refused(err) && !was {
		clear(n.tried) // the others may know why
	}
	s.Refused = refused(err)
	// It may have called here meanwhile.
	s.Away = !s.Refused && time.Since(time.UnixMilli(s.At)) > 90*time.Second
	n.seen[device] = s
	return news, s.Refused
}
