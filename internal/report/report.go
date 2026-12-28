// Package report sends a bug report that the user has written. It goes to a
// small receiver (the folder relay), which makes an issue of it, or to a form
// in the user's browser. Nothing is sent but what the user sees.
package report

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Relay is the address of the receiver, such as https://x.workers.dev/report.
// While it is empty, reports are only written in the browser.
// docs/BUG-REPORTS.md tells how a receiver is put up.
var Relay = ""

// Repo is where the issues are.
const Repo = "https://github.com/patricklind/GeekTerm"

// The receiver has the same limits.
const (
	maxTitle = 120
	maxText  = 4000
	maxURL   = 8000 // GitHub refuses longer addresses
)

// Report is all that is sent.
type Report struct {
	Title   string `json:"title"`
	Text    string `json:"text"`
	Version string `json:"version"`
	System  string `json:"system"`
}

func (r *Report) check() error {
	r.Title, r.Text = strings.TrimSpace(r.Title), strings.TrimSpace(r.Text)
	switch {
	case r.Title == "" || r.Text == "":
		return errors.New("write what went wrong")
	case utf8.RuneCountInString(r.Title) > maxTitle || utf8.RuneCountInString(r.Text) > maxText:
		return errors.New("the report is too long")
	case strings.Contains(r.Title+r.Text, "PRIVATE KEY-----"):
		return errors.New("there is a private key in the text; take it out, as everyone can read a report")
	}
	return nil
}

var client = func() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	return &http.Client{Transport: t, Timeout: 30 * time.Second,
		// The report is for the receiver, and nobody that it points to.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}()

// Send gives the report to the receiver, and returns the address of the issue.
func Send(ctx context.Context, r Report) (string, error) {
	if err := r.check(); err != nil {
		return "", err
	}
	if Relay == "" {
		return "", errors.New("this copy of GeekTerm can only report through the browser")
	}
	b, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, Relay, bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "GeekTerm") // and nothing about this computer
	res, err := client.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) { // without the address
			err = u.Err
		}
		return "", fmt.Errorf("the report could not be sent: %w", err)
	}
	defer res.Body.Close()
	var got struct{ Number int }
	switch err := json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&got); {
	case res.StatusCode == http.StatusTooManyRequests:
		return "", errors.New("too many reports have been sent; try again later, or use GitHub in the browser")
	case res.StatusCode != http.StatusCreated && res.StatusCode != http.StatusOK || err != nil || got.Number < 1:
		return "", errors.New("the report was not taken; use GitHub in the browser")
	}
	return fmt.Sprintf("%s/issues/%d", Repo, got.Number), nil
}

// Form is the address of a form on GitHub where the report is filled in.
func Form(r Report) (string, error) {
	if err := r.check(); err != nil {
		return "", err
	}
	// In a block of code, as the receiver does it: output from a terminal has
	// many signs that would otherwise change how it looks.
	fence := "```"
	for strings.Contains(r.Text, fence) {
		fence += "`"
	}
	title := strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, r.Title)
	q := url.Values{"title": {title}, "labels": {"bug"}, "body": {fmt.Sprintf("%stext\n%s\n%s\n\nGeekTerm %s, %s\n", fence, r.Text, fence, r.Version, r.System)}}
	u := Repo + "/issues/new?" + q.Encode()
	if len(u) > maxURL {
		return "", errors.New("the text is too long for the browser; make it shorter")
	}
	return u, nil
}
