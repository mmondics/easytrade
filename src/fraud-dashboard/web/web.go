// Package web holds the dashboard page, built into the binary.
package web

import _ "embed"

// Index is the dashboard page. It loads nothing else: its styles, script and charts are
// all inline, so it works on clusters without internet access.
//
//go:embed index.html
var Index []byte
