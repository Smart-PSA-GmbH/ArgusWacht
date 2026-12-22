// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package directory

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type keycloakConfig struct {
	URL       string `json:"url"`
	Realm     string `json:"realm"`
	ClientID  string `json:"client_id"`
	SecretEnv string `json:"secret_env"`
}

func (k keycloakConfig) valid() bool {
	return endpoint(k.URL, "https") && scopeName.MatchString(k.Realm) && k.Realm != "." && k.Realm != ".." &&
		k.ClientID != "" && envName.MatchString(k.SecretEnv) && os.Getenv(k.SecretEnv) != ""
}

func (s *source) loadKeycloak(ctx context.Context, add func(account) error) error {
	k := s.Keycloak
	client := &http.Client{
		Transport:     &http.Transport{TLSClientConfig: s.tlsConfig},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       15 * time.Second,
	}
	defer client.CloseIdleConnections()
	base := strings.TrimRight(k.URL, "/")
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {k.ClientID}, "client_secret": {os.Getenv(k.SecretEnv)}}
	if form.Get("client_secret") == "" {
		return errData
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/realms/"+k.Realm+"/protocol/openid-connect/token", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if requestJSON(client, req, &token) != nil || token.AccessToken == "" {
		return errData
	}

	for first := 0; first <= maxAccounts; {
		path := fmt.Sprintf("%s/admin/realms/%s/users?briefRepresentation=true&first=%d&max=%d", base, k.Realm, first, pageSize)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token.AccessToken)
		var users []struct {
			ID      string `json:"id"`
			Enabled *bool  `json:"enabled"`
		}
		if requestJSON(client, req, &users) != nil || users == nil || len(users) > pageSize {
			return errData
		}
		if len(users) == 0 {
			return nil
		}
		for _, u := range users {
			if u.Enabled == nil {
				return errData
			}
			a := account{User: u.ID, Status: "active", Principal: "directory/keycloak/" + s.Name + "/" + u.ID}
			if !*u.Enabled {
				a.Status = "disabled"
			}
			if err := add(a); err != nil {
				return err
			}
		}
		first += len(users)
	}
	return errData
}

func requestJSON(client *http.Client, req *http.Request, dst any) error {
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errData
	}
	const limit = 2 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(body) > limit {
		return errData
	}
	return json.Unmarshal(body, dst)
}
