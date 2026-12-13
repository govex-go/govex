// Package play holds the ordinary Go behind the live examples.
package play

import "embed"

// Sources contains these files, so each example can show the code it runs.
//
//go:embed board.go fractal.go jobs.go mines.go packages.go regex.go sheet.go wall.go
var Sources embed.FS
