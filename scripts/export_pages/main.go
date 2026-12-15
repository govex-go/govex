// Command export_pages writes the static GitHub Pages copy of website/.
// It is a thin wrapper around `govex export` with the site's defaults.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/newoxanamerym/GoVex/internal/cli"
)

func main() {
	projectDir := flag.String("project", "website", "GoVex project directory")
	outDir := flag.String("out", "dist/pages", "Output directory for static GitHub Pages files")
	basePath := flag.String("base", "/GoVex", "URL base path (e.g. /GoVex or empty for root)")
	flag.Parse()

	if _, err := cli.Export(cli.ExportOptions{
		ProjectDir: *projectDir,
		OutDir:     *outDir,
		BasePath:   *basePath,
		ClientJS:   true, // The compare page runs a component in the browser
	}); err != nil {
		fmt.Fprintf(os.Stderr, "export_pages: %v\n", err)
		os.Exit(1)
	}
}
