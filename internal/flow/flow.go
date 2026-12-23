// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package flow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Alert struct {
	IncidentID      string `json:"incident_id"`
	Timestamp       string `json:"timestamp"`
	Host            string `json:"host"`
	Platform        string `json:"platform"`
	Service         string `json:"service"`
	Action          string `json:"action"`
	Reason          string `json:"reason"`
	Message         string `json:"message"`
	Type            string `json:"type"`
	DeviceName      string `json:"deviceName"`
	DeviceNameLower string `json:"devicename"`
	Serial          string `json:"serial"`
	UserID          string `json:"userid"`
	BeaconMAC       string `json:"beacon_mac"`
	GatewayMAC      string `json:"gateway_mac"`
	Longitude       string `json:"long"`
	Latitude        string `json:"lat"`
}

// Button maps the incident to the fields expected by the FloriaX button flow.
func (a Alert) Button() Alert {
	a.Type = "IT-Sicherheitsalarm"
	a.DeviceName, a.DeviceNameLower = a.Host, a.Host
	a.Serial, a.UserID = a.IncidentID, a.Message
	a.BeaconMAC, a.GatewayMAC, a.Longitude, a.Latitude = "", "", "", ""
	return a
}

type Client struct {
	url        string
	httpClient *http.Client
}

var triggerPath = regexp.MustCompile(`^/api/v1/flows/trigger/web/(?i:[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12})$`)

func New(rawURL string) (*Client, error) {
	return NewEndpoint(rawURL, "")
}

func endpointURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.ForceQuery ||
		u.User != nil || strings.ContainsAny(raw, "# \\") || strings.HasSuffix(u.Host, ":") {
		return nil, false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return nil, false
		}
	}
	_, err = url.QueryUnescape(u.RawQuery)
	return u, err == nil
}

// ValidOrigin accepts a relay origin without a path, credentials or query.
func ValidOrigin(raw string) bool {
	u, ok := endpointURL(raw)
	return ok && raw == u.Scheme+"://"+u.Host && !strings.EqualFold(u.Hostname(), "app.groupalarm.com")
}

// NewEndpoint validates locally. Only an administrator can opt in to an
// additional relay origin. The URL supplied by the UI cannot select another.
func NewEndpoint(rawURL, allowedOrigin string) (*Client, error) {
	invalid := errors.New("ungültige URL für den GroupAlarm-HTTP-Trigger")
	u, ok := endpointURL(rawURL)
	if !ok {
		return nil, invalid
	}
	if strings.EqualFold(u.Hostname(), "app.groupalarm.com") {
		if u.Scheme != "https" || !strings.EqualFold(strings.TrimSuffix(u.Host, ":443"), "app.groupalarm.com") || !triggerPath.MatchString(u.EscapedPath()) {
			return nil, invalid
		}
	} else if !ValidOrigin(allowedOrigin) || u.Scheme+"://"+u.Host != allowedOrigin {
		return nil, invalid
	}
	return &Client{
		url: rawURL,
		httpClient: &http.Client{
			Timeout:   6 * time.Second,
			Transport: &http.Transport{DisableKeepAlives: true},
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// Rejected records a non-2xx response without exposing a trigger URL.
type Rejected int

func (e Rejected) Error() string {
	return fmt.Sprintf("GroupAlarm-HTTP-Trigger antwortete mit HTTP %d", int(e))
}

// Send reports HTTP acceptance only. A timeout can leave the outcome unknown.
func (c *Client) Send(ctx context.Context, alert Alert) error {
	body, err := json.Marshal(alert.Payload())
	if err != nil {
		return errors.New("Alarmmeldung konnte nicht als JSON kodiert werden")
	}
	// Only a failed connection attempt is safe to repeat. Once a request
	// might have reached the trigger, leave it for reconciliation.
	ctx, cancel := context.WithTimeout(ctx, c.httpClient.Timeout)
	defer cancel()
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
		if err != nil {
			return errors.New("GroupAlarm-Anfrage konnte nicht erstellt werden")
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.GetBody = nil

		resp, err := c.httpClient.Do(req)
		if err != nil {
			var dial *net.OpError
			if attempt == 0 && ctx.Err() == nil && errors.As(err, &dial) && dial.Op == "dial" {
				select {
				case <-time.After(250 * time.Millisecond):
					continue
				case <-ctx.Done():
				}
			}
			// net/http errors can contain the secret trigger URL.
			return errors.New("HTTP-Übertragung an GroupAlarm fehlgeschlagen, Annahme unklar")
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return Rejected(resp.StatusCode)
		}
		return nil
	}
}

const WarningType = "IT-Sicherheitswarnung"

// Payload keeps the alarm button contract separate from a Messenger post.
func (a Alert) Payload() any {
	if a.Type != WarningType {
		return a
	}
	return map[string]string{
		"type": a.Type, "message": a.Message, "incident_id": a.IncidentID,
		"host": a.Host, "platform": a.Platform, "timestamp": a.Timestamp,
		"service": a.Service, "action": a.Action, "reason": a.Reason,
	}
}
