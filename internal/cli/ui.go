package cli

import (
	"fmt"
	"os"
	"strings"
)

// ANSI color helpers (automatically disabled if NO_COLOR is set).
var noColor = os.Getenv("NO_COLOR") != ""

func ansi(code, s string) string {
	if noColor {
		return s
	}
	return "\033[" + code + "m" + s + "\033[0m"
}

func Bold(s string) string   { return ansi("1", s) }
func Dim(s string) string    { return ansi("2", s) }
func Red(s string) string    { return ansi("31", s) }
func Green(s string) string  { return ansi("32", s) }
func Yellow(s string) string { return ansi("33", s) }
func Cyan(s string) string   { return ansi("36", s) }
func BoldRed(s string) string {
	return ansi("1;31", s)
}
func BoldCyan(s string) string {
	return ansi("1;36", s)
}
func BoldGreen(s string) string {
	return ansi("1;32", s)
}

func PrintDevBanner(port int, projectDir string) {
	fmt.Println()
	fmt.Printf("  %s  %s\n", BoldCyan("⚡ GoVex Dev"), Dim("(Compiler: Vex)"))
	fmt.Printf("  %s  Local:   %s\n", Green("➜"), Bold(Cyan(fmt.Sprintf("http://localhost:%d", port))))
	fmt.Printf("  %s  Project: %s\n", Green("➜"), Dim(projectDir))
	fmt.Println()
}

func PrintBuildError(stage string, err error) {
	fmt.Fprintf(os.Stderr, "\n  %s %s\n", BoldRed("✗ "+stage), Dim("─────────────────────────────"))
	for _, line := range strings.Split(strings.TrimSpace(err.Error()), "\n") {
		fmt.Fprintf(os.Stderr, "    %s\n", Red(line))
	}
	fmt.Fprintln(os.Stderr)
}
