// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package apidoc provides the same offline API reference for the console
// and for static sites. All URLs are relative to the document directory.
package apidoc

import _ "embed"

//go:embed index.html
var HTML []byte

//go:embed portal.css
var CSS []byte

//go:embed portal.js
var JS []byte
