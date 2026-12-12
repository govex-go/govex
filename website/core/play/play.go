// Package play holds the ordinary Go behind the live examples.
package play

import "embed"

// Sources contains these files, so each example can show the code it runs.
//
//go:embed board.go mines.go packages.go regex.go wall.go
var Sources embed.FS
