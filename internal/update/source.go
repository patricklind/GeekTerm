package update

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

// Source gives Wails' updater the releases. Wails puts the new program in the
// place of the old, and the old one back if the new cannot be put there or be
// started.
type Source struct {
	// Progress is told about each per cent, if it is set.
	Progress func(percent int)

	once   sync.Once
	client *http.Client
	mu     sync.Mutex
	err    error
	feed   *Feed // of the last new version
}

var _ updater.Provider = (*Source)(nil)

const (
	checkTime = 30 * time.Second
	quietTime = 60 * time.Second // without a byte
)

func (s *Source) Name() string { return "GeekTerm" }

// Err is why the last check failed. Wails keeps only its text.
func (s *Source) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *Source) Check(ctx context.Context, req updater.CheckRequest) (*updater.Release, error) {
	r, err := s.check(ctx, req)
	s.mu.Lock()
	s.err = err
	s.mu.Unlock()
	return r, err
}

func (s *Source) check(ctx context.Context, req updater.CheckRequest) (*updater.Release, error) {
	key, err := public()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, checkTime)
	defer cancel()
	res, err := s.get(ctx, Base+"/latest/download/"+Name)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, errors.New("the newest release says nothing about updates")
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server with the releases answered %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxFeed+1))
	if err != nil {
		return nil, reach(err)
	}
	if len(b) > maxFeed {
		return nil, errForeign
	}
	f, err := Open(b, key)
	if err != nil {
		return nil, err
	}
	if !Newer(f.Version, req.CurrentVersion) {
		return nil, nil
	}
	s.mu.Lock()
	s.feed = f
	s.mu.Unlock()
	r := &updater.Release{Version: f.Version, Notes: f.Notes, PublishedAt: f.Published}
	// Without a file the user can still be told that there is a new version.
	if x := f.file(req.Platform, req.Arch); x != nil {
		d, _ := hex.DecodeString(x.SHA512)
		r.Artifact = updater.Artifact{Filename: x.Name, Size: x.Size, Platform: req.Platform, Arch: req.Arch}
		r.Verification = &updater.Verification{DigestAlgo: "sha512", Digest: d}
	}
	return r, nil
}

// Download writes the file. Wails compares it with the signed digest before it
// is unpacked.
func (s *Source) Download(ctx context.Context, r *updater.Release, w io.Writer, tell func(written, total int64)) error {
	if r.Artifact.Filename == "" || r.Verification == nil || len(r.Verification.Digest) != digestLen {
		return errors.New("there is no new version for this kind of computer")
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	quiet := time.AfterFunc(quietTime, func() { cancel(errors.New("the download stopped; try again")) })
	defer quiet.Stop()
	res, err := s.get(ctx, Base+"/download/v"+url.PathEscape(r.Version)+"/"+url.PathEscape(r.Artifact.Filename))
	if err != nil {
		return why(ctx, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the server with the releases answered %d", res.StatusCode)
	}
	total, done, shown := r.Artifact.Size, int64(0), -1
	body, buf := io.LimitReader(res.Body, total+1), make([]byte, 64<<10)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			quiet.Reset(quietTime)
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
			done += int64(n)
			tell(done, total)
			if p := int(done * 100 / total); p != shown && s.Progress != nil {
				shown = p
				s.Progress(min(p, 100))
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return why(ctx, reach(err))
		}
	}
	if done != total {
		return errors.New("the file is not as long as it should be; nothing was changed")
	}
	return nil
}

func why(ctx context.Context, err error) error {
	if c := context.Cause(ctx); c != nil {
		return c
	}
	return err
}

func (s *Source) get(ctx context.Context, address string) (*http.Response, error) {
	s.once.Do(func() {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.ResponseHeaderTimeout = checkTime
		base, _ := url.Parse(Base)
		s.client = &http.Client{Transport: t, CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > 5 || r.URL.Scheme != "https" && r.URL.Scheme != base.Scheme {
				return errors.New("the server with the releases points to a place that is not secure")
			}
			return nil
		}}
	})
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "GeekTerm") // and nothing about this computer
	res, err := s.client.Do(r)
	if err != nil {
		return nil, reach(err)
	}
	return res, nil
}

func reach(err error) error {
	return fmt.Errorf("the server with the releases could not be reached: %w", plain(err))
}

// plain takes the address away, which says nothing to the user.
func plain(err error) error {
	if u := (*url.Error)(nil); errors.As(err, &u) {
		return u.Err
	}
	return err
}
