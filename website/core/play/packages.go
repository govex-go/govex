package play

import "strings"

type Package struct{ Path, Does string }

// SearchPackages matches every word of query against the path and the description.
func SearchPackages(query string) []Package {
	words := strings.Fields(strings.ToLower(query))
	var found []Package
next:
	for _, p := range Packages {
		text := strings.ToLower(p.Path + " " + p.Does)
		for _, w := range words {
			if !strings.Contains(text, w) {
				continue next
			}
		}
		found = append(found, p)
	}
	return found
}

var Packages = []Package{
	{"archive/tar", "Read and write tar archives"},
	{"archive/zip", "Read and write ZIP archives"},
	{"bufio", "Buffered reading and writing"},
	{"bytes", "Work with byte slices"},
	{"compress/gzip", "Read and write gzip files"},
	{"container/heap", "Heap operations on any sortable type"},
	{"context", "Deadlines, cancellation and request values"},
	{"crypto/rand", "Secure random numbers"},
	{"crypto/sha256", "SHA-224 and SHA-256 hashes"},
	{"crypto/tls", "TLS connections"},
	{"database/sql", "One interface for SQL databases"},
	{"embed", "Files compiled into the binary"},
	{"encoding/base64", "Base64 text encoding"},
	{"encoding/csv", "Read and write CSV files"},
	{"encoding/json", "Encode and decode JSON"},
	{"errors", "Create, wrap and compare errors"},
	{"flag", "Command line flags"},
	{"fmt", "Formatted printing and scanning"},
	{"go/format", "Format Go source the way gofmt does"},
	{"hash/fnv", "Fast hashes that are not for security"},
	{"html/template", "HTML templates that escape their data"},
	{"image/png", "Encode and decode PNG images"},
	{"io", "Readers and writers"},
	{"io/fs", "File system interfaces"},
	{"log/slog", "Structured logging"},
	{"maps", "Generic functions for maps"},
	{"math", "Constants and mathematical functions"},
	{"math/big", "Numbers of any size"},
	{"math/rand/v2", "Fast random numbers that are not for security"},
	{"net/http", "HTTP client and server"},
	{"net/netip", "IP addresses as small values"},
	{"net/url", "Parse and build URLs"},
	{"os", "Files, environment and processes"},
	{"os/exec", "Run other programs"},
	{"path/filepath", "File paths for the current system"},
	{"reflect", "Inspect types at run time"},
	{"regexp", "Regular expressions in linear time"},
	{"runtime/pprof", "Write CPU and memory profiles"},
	{"slices", "Generic functions for slices"},
	{"sort", "Sort slices and collections"},
	{"strconv", "Convert strings to and from numbers"},
	{"strings", "Search, split and change text"},
	{"sync", "Mutexes, wait groups and once"},
	{"sync/atomic", "Atomic memory operations"},
	{"testing", "Tests, benchmarks and fuzzing"},
	{"text/template", "Templates for plain text"},
	{"time", "Dates, durations and timers"},
	{"unicode/utf8", "UTF-8 encoded text"},
}
