package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// mostNMS is larger, as LibreNMS gives the whole list at once with all it
// knows of each device.
const mostNMS = 64 << 20

// Filters of LibreNMS: those that find a part of the text, and those that want
// all of it.
var (
	nmsPart   = []string{"location", "hostname", "display", "hardware", "version", "features"}
	nmsWhole  = []string{"os", "type", "sysName"}
	nmsStates = []string{"active", "up", "down", "ignored", "disabled"}
)

// nmsFilter tidies what is asked for. LibreNMS gives everything when it does
// not know a question, so that is found out here.
func nmsFilter(text string) (string, error) {
	text = strings.TrimPrefix(strings.TrimSpace(text), "?")
	v, err := url.ParseQuery(text)
	if err != nil || len(text) > 1000 || strings.ContainsFunc(text, unicode.IsControl) {
		return "", errors.New("the filter must be written as status=active&location=Copenhagen")
	}
	for k, l := range v {
		switch {
		case slices.Contains(l, ""):
			return "", fmt.Errorf("the filter cannot use %q", k)
		case k == "status":
			if len(l) > 1 || !slices.Contains(nmsStates, l[0]) {
				return "", errors.New("status must be one of active, up, down, ignored and disabled")
			}
		case !slices.Contains(nmsPart, k) && !slices.Contains(nmsWhole, k):
			return "", fmt.Errorf("the filter cannot use %q", k)
		}
	}
	return v.Encode(), nil
}

// nmsDevice has only what is used: the answer may hold the SNMP secrets of the
// equipment, if the token is allowed more than it needs.
type nmsDevice struct {
	ID       int64   `json:"device_id"`
	Hostname string  `json:"hostname"`
	SysName  string  `json:"sysName"`
	Display  string  `json:"display"`
	IP       string  `json:"ip"`
	OwnIP    string  `json:"overwrite_ip"`
	OS       string  `json:"os"`
	Hardware string  `json:"hardware"`
	Version  string  `json:"version"`
	Features string  `json:"features"`
	Type     string  `json:"type"`
	Location string  `json:"location"`
	Status   numeric `json:"status"`
	Ignore   numeric `json:"ignore"`
	Disabled numeric `json:"disabled"`
}

// shown is the name on the pages. Until version 26.1 the list has the template
// that the name is made from.
func (r *nmsDevice) shown() string {
	host := r.Hostname
	if _, err := netip.ParseAddr(host); err == nil && r.SysName != "" {
		host = r.SysName
	}
	ip := r.OwnIP
	if ip == "" {
		ip = r.IP
	}
	of := map[string]string{"hostname": r.Hostname, "sysName": r.SysName, "sysName_fallback": host, "ip": ip}
	s := nmsField.ReplaceAllStringFunc(r.Display, func(m string) string { return of[nmsField.FindStringSubmatch(m)[1]] })
	if strings.Contains(s, "{{") {
		return ""
	}
	return s
}

var nmsField = regexp.MustCompile(`\{\{ *\$?(hostname|sysName_fallback|sysName|ip) *\}\}`)

// numeric is 0 or 1 now, but has also been true and "1".
type numeric bool

func (n *numeric) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	*n = s == "1" || s == "true"
	return nil
}

type nmsAnswer struct {
	Status  string  `json:"status"`
	Devices nmsPage `json:"devices"`
}

type nmsPage struct {
	list []nmsDevice
	any  bool
}

func (p *nmsPage) UnmarshalJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	if t, err := d.Token(); err != nil || t != json.Delim('[') {
		return errors.New("not a list")
	}
	p.any = true
	for d.More() {
		var r nmsDevice
		if len(p.list) > mostAll {
			return nil // one more than there may be
		}
		if err := d.Decode(&r); err != nil {
			return err
		}
		p.list = append(p.list, r)
	}
	return nil
}

func (r *nmsDevice) fits(filter url.Values) bool {
	have := map[string]string{"location": r.Location, "hostname": r.Hostname, "display": r.Display, "hardware": r.Hardware, "version": r.Version, "features": r.Features, "os": r.OS, "type": r.Type, "sysName": r.SysName}
	for k, want := range filter {
		if k == "status" {
			continue // the server has done it
		}
		if !slices.ContainsFunc(want, func(w string) bool {
			if slices.Contains(nmsWhole, k) {
				return strings.EqualFold(have[k], w)
			}
			return strings.Contains(strings.ToLower(have[k]), strings.ToLower(w))
		}) {
			return false
		}
	}
	return true
}

func readNMS(ctx context.Context, c *http.Client, base, filter, token string) ([]Device, error) {
	v, err := url.ParseQuery(filter)
	if err != nil {
		return nil, err
	}
	// It takes one question at a time; the rest is sorted out here.
	q := url.Values{}
	if s := v.Get("status"); s != "" {
		q.Set("type", s)
	} else {
		for _, k := range slices.Concat(nmsPart, nmsWhole) {
			if len(v[k]) == 1 && k != "display" { // older ones look in the template
				q.Set("type", k)
				q.Set("query", v.Get(k))
				break
			}
		}
	}
	address := base + "/api/v0/devices"
	if len(q) > 0 {
		address += "?" + q.Encode()
	}
	body, err := get(ctx, c, "LibreNMS", address, "X-Auth-Token", token, mostNMS)
	if err != nil {
		return nil, err
	}
	var a nmsAnswer
	if json.Unmarshal(body, &a) != nil || a.Status != "ok" || !a.Devices.any {
		return nil, fmt.Errorf("the answer does not come from %s", "LibreNMS")
	}
	if len(a.Devices.list) > mostAll {
		return nil, tooMany("LibreNMS")
	}
	if len(a.Devices.list) == 0 {
		return nil, errors.New("LibreNMS shows no devices; the filter fits none, or the user that the token belongs to may see none")
	}
	out, seen := []Device{}, map[int64]bool{}
	for _, r := range a.Devices.list {
		r.Display = r.shown()
		if r.ID <= 0 || seen[r.ID] || !r.fits(v) {
			continue
		}
		seen[r.ID] = true
		d := Device{Key: fmt.Sprintf("%s/device/%d/", base, r.ID), Host: clean(r.Hostname), Site: clean(r.Location), Role: clean(r.Type), Platform: clean(r.OS), Model: clean(r.Hardware), Kind: kind(r.OS)}
		for _, n := range []string{r.Display, r.SysName, r.Hostname} {
			if d.Name = clean(n); d.Name != "" {
				if _, err := netip.ParseAddr(d.Name); err != nil {
					break
				}
			}
		}
		// The address that was found, or the one that it asks at.
		for _, ip := range []string{r.OwnIP, r.IP, r.Hostname} {
			if at, err := netip.ParseAddr(strings.TrimSpace(ip)); err == nil {
				d.Address = at.String()
				break
			}
		}
		if d.Address == "" {
			d.Address = d.Host
		}
		switch {
		case bool(r.Disabled):
			d.Status = "disabled"
		case bool(r.Ignore):
			d.Status = "ignored"
		case bool(r.Status):
			d.Status = "up"
		default:
			d.Status = "down"
		}
		out = append(out, d)
	}
	return out, nil
}
