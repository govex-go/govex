// Package clientjs is the part of Vex that lets a component run in the browser (RFC #87).
//
// runtime.js holds JavaScript versions of the Go that components use, such as
// strings.TrimSpace, whole numbers and WriteAttr. Each one returns exactly what Go
// returns, or throws a RangeError when JavaScript cannot, for example past 2^53.
package clientjs

import _ "embed"

// Runtime is the JavaScript that translated components call. It declares $rt.
//
//go:embed runtime.js
var Runtime string
