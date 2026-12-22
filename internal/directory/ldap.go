// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package directory

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
)

type ldapConfig struct {
	URL             string `json:"url"`
	BindDN          string `json:"bind_dn"`
	PasswordEnv     string `json:"password_env"`
	BaseDN          string `json:"base_dn"`
	Domain          string `json:"domain"`
	StatusAttribute string `json:"status_attribute"`
	ActiveValue     string `json:"active_value"`
	DisabledValue   string `json:"disabled_value"`
}

func (l ldapConfig) valid(ad bool) bool {
	if !endpoint(l.URL, "ldaps") || strings.TrimSpace(l.BindDN) == "" || !envName.MatchString(l.PasswordEnv) ||
		os.Getenv(l.PasswordEnv) == "" || strings.TrimSpace(l.BaseDN) == "" {
		return false
	}
	if _, err := ldap.ParseDN(l.BaseDN); err != nil {
		return false
	}
	if ad {
		return scopeName.MatchString(l.Domain) && l.StatusAttribute == "" && l.ActiveValue == "" && l.DisabledValue == ""
	}
	return l.Domain == "" && regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9-]{0,62}$`).MatchString(l.StatusAttribute) &&
		l.ActiveValue != "" && l.DisabledValue != "" && l.ActiveValue != l.DisabledValue
}

func (s *source) loadLDAP(ctx context.Context, add func(account) error) error {
	l := s.LDAP
	u, err := url.Parse(l.URL)
	if err != nil {
		return err
	}
	port := u.Port()
	if port == "" {
		port = "636"
	}
	dialer := tls.Dialer{Config: s.tlsConfig, NetDialer: &net.Dialer{Timeout: 10 * time.Second}}
	raw, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	conn := ldap.NewConn(raw, true)
	conn.SetTimeout(10 * time.Second)
	conn.Start()
	defer conn.Close()
	if err := conn.Bind(l.BindDN, os.Getenv(l.PasswordEnv)); err != nil {
		return err
	}
	return s.search(conn.Search, add)
}

func (s *source) search(query func(*ldap.SearchRequest) (*ldap.SearchResult, error), add func(account) error) error {
	l := s.LDAP
	filter, attrs := "(objectClass=posixAccount)", []string{"uid", l.StatusAttribute, "entryUUID"}
	if l.Domain != "" {
		filter, attrs = "(&(objectCategory=person)(objectClass=user))", []string{"sAMAccountName", "userAccountControl", "objectGUID"}
	}
	page := ldap.NewControlPaging(pageSize)
	req := ldap.NewSearchRequest(l.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 0, 10, false, filter, attrs, []ldap.Control{page})
	for i := 0; i <= maxAccounts/pageSize; i++ {
		result, err := query(req)
		if err != nil || len(result.Referrals) > 0 {
			return errData
		}
		for _, e := range result.Entries {
			a, err := s.ldapAccount(e, attrs)
			if err != nil {
				return err
			}
			if err := add(a); err != nil {
				return err
			}
		}
		control := ldap.FindControl(result.Controls, ldap.ControlTypePaging)
		if control == nil {
			return nil
		}
		next, ok := control.(*ldap.ControlPaging)
		if !ok {
			return errData
		}
		if len(next.Cookie) == 0 {
			return nil
		}
		page.SetCookie(next.Cookie)
	}
	return errData
}

func (s *source) ldapAccount(e *ldap.Entry, attrs []string) (account, error) {
	user := e.GetEqualFoldAttributeValues(attrs[0])
	status := e.GetEqualFoldAttributeValues(attrs[1])
	if len(user) != 1 || user[0] == "" || len(status) != 1 {
		return account{}, errData
	}
	l := s.LDAP
	a := account{User: user[0], Status: "active"}
	if l.Domain != "" {
		flags, err := strconv.ParseUint(status[0], 10, 32)
		if err != nil || strings.Contains(user[0], `\`) {
			return account{}, errData
		}
		if flags&2 != 0 {
			a.Status = "disabled"
		}
		a.User = l.Domain + `\` + a.User
	} else {
		switch status[0] {
		case l.DisabledValue:
			a.Status = "disabled"
		case l.ActiveValue:
		default:
			return account{}, errData
		}
	}
	// A reusable login name alone is not a stable cross-server identity.
	ids := e.GetEqualFoldRawAttributeValues(attrs[2])
	if len(ids) == 1 && len(ids[0]) > 0 && len(ids[0]) <= 128 && (l.Domain == "" || len(ids[0]) == 16) {
		a.Principal = "directory/ldap/" + s.Name + "/" + hex.EncodeToString(ids[0])
	}
	return a, nil
}
