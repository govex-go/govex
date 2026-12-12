// Package demos holds the live examples. Each page shows the file that is running.
package demos

import "embed"

// Sources contains the example files exactly as they are compiled.
//
//go:embed *.gox
var Sources embed.FS
