package report

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

var good = Report{Title: " It stops ", Text: "I pressed ```x```\n& æ", Version: "0.4.1", System: "macOS (arm64)"}

func TestSend(t *testing.T) {
	status, body, calls := 201, `{"number":12}`, 0
	var got, agent string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		b, _ := io.ReadAll(r.Body)
		got, agent = string(b), r.UserAgent()
		w.Header().Set("Location", "/other")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	defer s.Close()
	Relay = s.URL + "/report"
	defer func() { Relay = "" }()

	u, err := Send(t.Context(), good)
	if err != nil || u != Repo+"/issues/12" || agent != "GeekTerm" {
		t.Fatal(u, err, agent)
	}
	var sent map[string]string
	if json.Unmarshal([]byte(got), &sent) != nil || len(sent) != 4 || sent["title"] != "It stops" || sent["text"] != good.Text {
		t.Error("sent", got)
	}
	for _, c := range []struct {
		status     int
		body, want string
	}{{429, `{"error":"x"}`, "too many"}, {502, `{}`, "not taken"}, {200, `<html>`, "not taken"}, {200, `{"number":-1}`, "not taken"}, {307, `{"number":3}`, "not taken"}} {
		status, body, calls = c.status, c.body, 0
		if u, err := Send(t.Context(), good); err == nil || !strings.Contains(err.Error(), c.want) || calls != 1 {
			t.Error(c, u, err, calls)
		}
	}
	calls = 0
	for _, r := range []Report{{}, {Title: "x"}, {Title: "x", Text: strings.Repeat("æ", 4001)}, {Title: strings.Repeat("x", 121), Text: "x"}, {Title: "x", Text: "-----BEGIN " + "RSA PRIVATE KEY-----"}} {
		if _, err := Send(t.Context(), r); err == nil {
			t.Error("sent", r.Title)
		}
	}
	if calls != 0 {
		t.Error("something bad was sent")
	}
	s.Close()
	if _, err := Send(t.Context(), good); err == nil || strings.Contains(err.Error(), "/report") || !strings.Contains(err.Error(), "could not be sent") {
		t.Error(err)
	}
	Relay = ""
	if _, err := Send(t.Context(), good); err == nil {
		t.Error("sent to nobody")
	}
}

func TestForm(t *testing.T) {
	raw, err := Form(good)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	if q := u.Query(); !strings.HasPrefix(raw, Repo+"/issues/new?") || q.Get("title") != "It stops" ||
		q.Get("body") != "````text\nI pressed ```x```\n& æ\n````\n\nGeekTerm 0.4.1, macOS (arm64)\n" {
		t.Error(raw)
	}
	if _, err := Form(Report{Title: "x", Text: strings.Repeat("æ", 4000)}); err == nil || !strings.Contains(err.Error(), "too long for the browser") {
		t.Error(err)
	}
}

// An address that is put in here must keep the report from others.
func TestRelayIsSecure(t *testing.T) {
	if Relay != "" && !strings.HasPrefix(Relay, "https://") {
		t.Error(Relay)
	}
}
