// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package provider

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"feuerwache.local/monitor/internal/control"
)

const (
	statuspage  = "/api/v2/summary.json"
	instatus    = "/summary.json"
	betterStack = "/index.json"
	maxBody     = 1 << 20
)

type source struct{ id, name, scope, base, path string }

var catalog = [...]source{
	{"ise", "iSE", "COBRA und weitere iSE-Dienste", "https://ise-online.statuspage.io", statuspage},
	{"groupalarm", "GroupAlarm", "Alarmierung, Apps, Schnittstellen und weitere Dienste", "https://status.groupalarm.com", statuspage},
	{"divera", "DIVERA 24/7", "Gesamtstatus ohne Angaben zu Einzelkomponenten", "https://divera247-status.de", instatus},
	{"alamos", "Alamos", "Zentrale Dienste für FE2 und aPager PRO, ohne lokale FE2-Instanzen", "https://alamos.betteruptime.com", betterStack},
	{"feuersoftware", "Feuer Software", "Connect, EinsatzApp und weitere zentrale Dienste", "https://status.feuersoftware.com", betterStack},
	{"feuersoftware-leitstellen", "Feuer Software – Leitstellen", "Veröffentlichte Leitstellenanbindungen aller Regionen", "https://leitstellen-status.feuersoftware.com", betterStack},
}

var errFeed = errors.New("Anbieterstatus nicht abrufbar")

func newClient() *http.Client {
	return &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     direct{},
	}
}

// net/http normally detaches dialing from cancellation for connection reuse.
// Each check has a single connection, so disabling also stops resolution/dialing.
type direct struct{}

func (direct) RoundTrip(req *http.Request) (*http.Response, error) {
	tr := &http.Transport{
		DialContext: func(_ context.Context, network, addr string) (net.Conn, error) {
			return dialPublic(req.Context(), network, addr)
		},
		DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10,
		TLSHandshakeTimeout: 5 * time.Second,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
	}
	return tr.RoundTrip(req)
}

// Reject mixed public/private answers and dial only the validated literal.
// net/http still authenticates the fixed host name in the TLS handshake.
func dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != "443" || !slices.ContainsFunc(catalog[:], func(src source) bool { return src.base == "https://"+host }) {
		return nil, errFeed
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || !publicOnly(ips) {
		return nil, errFeed
	}
	d := net.Dialer{Timeout: 3 * time.Second}
	for _, ip := range ips {
		if ctx.Err() != nil {
			break
		}
		c, err := d.DialContext(ctx, network, netip.AddrPortFrom(ip.Unmap(), 443).String())
		if err == nil {
			return c, nil
		}
	}
	return nil, errFeed
}

func publicOnly(ips []netip.Addr) bool {
	for _, ip := range ips {
		if !control.PublicSSHAddress(ip) {
			return false
		}
	}
	return len(ips) > 0
}

type report struct {
	status   string
	affected []string
}

func fetch(ctx context.Context, client *http.Client, src source) (report, error) {
	if !slices.Contains(catalog[:], src) {
		return report{}, errFeed
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.base+src.path, nil)
	if err != nil {
		return report{}, errFeed
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return report{}, errFeed
	}
	defer resp.Body.Close()
	kind, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	// Some Better Stack pages serve their advertised index.json as text/html.
	// Always parse strict JSON and require the expected status page identity.
	if err != nil || (kind != "application/json" && !(src.path == betterStack && kind == "text/html")) || resp.StatusCode != http.StatusOK || resp.ContentLength > maxBody {
		return report{}, errFeed
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(data) > maxBody || !utf8.Valid(data) {
		return report{}, errFeed
	}
	return parse(src, data)
}

// Reject ambiguous duplicate values for the fields that decide notifications.
type field string

func (f *field) UnmarshalJSON(raw []byte) error {
	var text string
	if *f != "" || json.Unmarshal(raw, &text) != nil || text == "" {
		return errFeed
	}
	*f = field(text)
	return nil
}

func parse(src source, data []byte) (report, error) {
	var r report
	switch src.path {
	case statuspage, instatus:
		var s struct {
			Page       struct{ URL, Status field }
			Status     struct{ Indicator field }
			Components []struct{ Name, Status string }
		}
		if json.Unmarshal(data, &s) != nil || strings.TrimSuffix(string(s.Page.URL), "/") != src.base {
			return report{}, errFeed
		}
		if src.path == instatus {
			// Instatus page.status has no separate outage severity.
			r.status = map[field]string{"UP": "operational", "HASISSUES": "degraded", "UNDERMAINTENANCE": "maintenance"}[s.Page.Status]
			break
		}
		r.status = map[field]string{"none": "operational", "minor": "degraded", "major": "outage", "critical": "outage", "maintenance": "maintenance"}[s.Status.Indicator]
		for _, c := range s.Components {
			switch c.Status {
			case "degraded_performance", "partial_outage", "major_outage", "under_maintenance":
				r.add(c.Name)
			}
		}
	case betterStack:
		var s struct {
			Data struct {
				Type       field
				Attributes struct {
					Status    field `json:"aggregate_state"`
					Subdomain string
					Domain    string `json:"custom_domain"`
				}
			}
			Included []struct {
				Type       string
				Attributes struct {
					Name   string `json:"public_name"`
					Status string
				}
			}
		}
		if json.Unmarshal(data, &s) != nil || s.Data.Type != "status_page" {
			return report{}, errFeed
		}
		a := s.Data.Attributes
		host := a.Domain
		if host == "" {
			host = a.Subdomain + ".betteruptime.com"
		}
		if "https://"+host != src.base {
			return report{}, errFeed
		}
		r.status = map[field]string{"operational": "operational", "degraded": "degraded", "downtime": "outage", "maintenance": "maintenance"}[a.Status]
		for _, c := range s.Included {
			if c.Type == "status_page_resource" && slices.Contains([]string{"degraded", "downtime", "maintenance"}, c.Attributes.Status) {
				r.add(c.Attributes.Name)
			}
		}
	}
	if r.status == "" {
		return report{}, errFeed
	}
	return r, nil
}

// Show bounded public labels locally, never incident descriptions, links or HTML.
func (r *report) add(name string) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 128 || len(r.affected) >= 12 || slices.Contains(r.affected, name) {
		return
	}
	for _, ch := range name {
		if !unicode.IsLetter(ch) && !unicode.IsDigit(ch) && !strings.ContainsRune(" -_.,()/+&®", ch) {
			return
		}
	}
	r.affected = append(r.affected, name)
}
