// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"feuerwache.local/monitor/internal/ipasn"
	"feuerwache.local/monitor/internal/ipcountry"
)

// Keep the edition even for an unmapped public address so a newer dataset
// cannot change the original decision.
type IPOrigin struct {
	IPCountry        string `json:"ip_country,omitempty"`
	IPCountryEdition string `json:"ip_country_edition,omitempty"`
}

func LocateIP(ip string) IPOrigin {
	if !ipcountry.Public(ip) {
		return IPOrigin{}
	}
	return IPOrigin{IPCountry: ipcountry.Lookup(ip), IPCountryEdition: ipcountry.Edition}
}

func (o IPOrigin) Foreign() bool {
	return o.IPCountry != "" && o.IPCountry != "DE"
}

// Network ownership is display-only, from the current local snapshot. Web
// events intentionally have no retained IP and cannot acquire network details.
func (e *Event) sourceDetails() {
	if !ipcountry.Public(e.IP) {
		return
	}
	e.IPPublic = true
	if e.IPCountryEdition == "" {
		e.IPOrigin = LocateIP(e.IP)
		e.IPCountryCurrent = true
	}
	e.IPASN, e.IPNetwork, e.IPPrefix = ipasn.Lookup(e.IP)
	if e.IPASN != 0 {
		e.IPNetworkEdition = ipasn.Edition
	}
}
