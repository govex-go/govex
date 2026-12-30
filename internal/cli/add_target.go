package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/govex-go/govex/internal/modfile"
)

func parseAddArgs(args []string) (addOptions, error) {
	opts := addOptions{ProjectDir: "."}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--as":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("govex add: --as requires an alias name")
			}
			i++
			opts.Alias = args[i]
		case "--allow-insecure-http":
			opts.AllowInsecureHTTP = true
		default:
			if strings.HasPrefix(arg, "-") {
				return opts, fmt.Errorf("govex add: unknown flag %q", arg)
			}
			if opts.Target == "" {
				opts.Target = arg
			} else {
				opts.ProjectDir = arg
			}
		}
	}
	if opts.Target == "" {
		return opts, fmt.Errorf("usage: govex add <url-or-repo[@version]> [--as <alias>] [--allow-insecure-http] [dir]")
	}
	return opts, nil
}

// func parseLockedTarget(lp modfile.LockedPackage) (parsedTarget, error) {
// 	return parseLockedTargetWithOptions(lp, false)
// }

func parseLockedTargetWithOptions(lp modfile.LockedPackage, allowInsecureHTTP bool) (parsedTarget, error) {
	if lp.Subpath != "" {
		if _, err := validateSubpath(lp.Subpath); err != nil {
			return parsedTarget{}, err
		}
	}
	if strings.HasPrefix(strings.TrimSpace(lp.Version), "-") {
		return parsedTarget{}, fmt.Errorf("unsafe package version %q", lp.Version)
	}
	raw := lp.Source
	if lp.Subpath != "" {
		raw += "//" + lp.Subpath
	}
	if lp.Version != "" && !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw += "@" + lp.Version
	}
	pt, err := parsePackageTargetWithOptions(raw, allowInsecureHTTP)
	if lp.Version != "" {
		pt.Version = lp.Version
	}
	return pt, err
}

func parsePackageTarget(raw string) (parsedTarget, error) {
	return parsePackageTargetWithOptions(raw, false)
}

func parsePackageTargetWithOptions(raw string, allowInsecureHTTP bool) (parsedTarget, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return parsedTarget{}, fmt.Errorf("empty package target")
	}
	if strings.HasPrefix(raw, "-") {
		return parsedTarget{}, fmt.Errorf("unsafe package target %q", raw)
	}

	// Direct HTTP(S) archive URL (.tar.gz, .tgz, .zip)
	lower := strings.ToLower(raw)
	if (strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")) &&
		(strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".zip")) {
		if strings.HasPrefix(lower, "http://") && !allowInsecureHTTP {
			return parsedTarget{}, fmt.Errorf("insecure http:// archive URL %q requires --allow-insecure-http (use https:// instead)", raw)
		}
		u, err := url.Parse(raw)
		if err != nil {
			return parsedTarget{}, err
		}
		return parsedTarget{
			Kind:            "archive",
			Source:          raw,
			Host:            u.Host,
			RepoPath:        strings.TrimPrefix(u.Path, "/"),
			Version:         "archive",
			ArchiveDownload: raw,
		}, nil
	}

	// SSH / explicit git protocol
	if strings.HasPrefix(raw, "git@") || strings.HasPrefix(raw, "ssh://") || strings.HasSuffix(strings.Split(raw, "@")[0], ".git") {
		if strings.HasPrefix(lower, "http://") && !allowInsecureHTTP {
			return parsedTarget{}, fmt.Errorf("insecure http:// git URL %q requires --allow-insecure-http (use https:// instead)", raw)
		}
		src, ver := splitVersionSuffix(raw)
		if strings.HasPrefix(ver, "-") {
			return parsedTarget{}, fmt.Errorf("unsafe package version %q", ver)
		}
		return parsedTarget{
			Kind:    "git",
			Source:  src,
			Version: ver,
		}, nil
	}

	if strings.HasPrefix(lower, "http://") && !allowInsecureHTTP {
		return parsedTarget{}, fmt.Errorf("insecure http:// package URL %q requires --allow-insecure-http (use https:// instead)", raw)
	}

	cleaned := strings.TrimPrefix(raw, "https://")
	cleaned = strings.TrimPrefix(cleaned, "http://")
	srcAndSub, ver := splitVersionSuffix(cleaned)
	if strings.HasPrefix(ver, "-") {
		return parsedTarget{}, fmt.Errorf("unsafe package version %q", ver)
	}

	src := srcAndSub
	subpath := ""
	if idx := strings.Index(srcAndSub, "//"); idx != -1 {
		src = srcAndSub[:idx]
		var err error
		subpath, err = validateSubpath(srcAndSub[idx+2:])
		if err != nil {
			return parsedTarget{}, err
		}
	}
	src = strings.TrimSuffix(strings.TrimSuffix(src, "/"), ".git")

	parts := strings.SplitN(src, "/", 2)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return parsedTarget{}, fmt.Errorf("invalid package target %q (expected host/owner/repo[@version] or archive URL)", raw)
	}
	host := strings.ToLower(parts[0])
	repoPath := parts[1]

	kind := "git"
	if host == "github.com" || host == "gitlab.com" || host == "codeberg.org" {
		kind = "forge"
	}
	return parsedTarget{
		Kind:     kind,
		Source:   host + "/" + repoPath,
		Host:     host,
		RepoPath: repoPath,
		Subpath:  subpath,
		Version:  ver,
	}, nil
}

func splitVersionSuffix(s string) (string, string) {
	// Only an `@` inside the path part is a version separator, so a `user@`
	// in `ssh://user@host/path` or `user@host:path` is left alone.
	pathStart := strings.IndexByte(s, '/')
	if scheme := strings.Index(s, "://"); scheme != -1 {
		pathStart = len(s)
		if slash := strings.IndexByte(s[scheme+3:], '/'); slash != -1 {
			pathStart = scheme + 3 + slash
		}
	} else if colon := strings.IndexByte(s, ':'); colon != -1 && (pathStart == -1 || colon < pathStart) {
		pathStart = colon
	}
	at := strings.LastIndexByte(s, '@')
	if at > pathStart && at != -1 {
		return s[:at], s[at+1:]
	}
	return s, ""
}

// comparePkgVersion compares two package versions numerically when both are
// semver tags (vMAJOR.MINOR.PATCH). Returns >0 if a > b, <0 if a < b, 0 if equal
// or not directly comparable.
func comparePkgVersion(a, b string) int {
	if a == b {
		return 0
	}
	pa, okA := parseSemverParts(a)
	pb, okB := parseSemverParts(b)
	if !okA || !okB {
		return 0
	}
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] > pb[i] {
				return 1
			}
			return -1
		}
	}
	return 0
}

func parseSemverParts(v string) ([3]int, bool) {
	var out [3]int
	s := strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(s, "-+"); idx != -1 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func packageDirName(source, subpath, version string) string {
	canon := source
	if subpath != "" {
		canon += "//" + subpath
	}
	sum := sha256.Sum256([]byte(canon))
	hash8 := hex.EncodeToString(sum[:4])

	base := filepath.Base(source)
	if subpath != "" {
		base = filepath.Base(subpath)
	}
	base = strings.TrimSuffix(base, ".tar.gz")
	base = strings.TrimSuffix(base, ".tgz")
	base = strings.TrimSuffix(base, ".zip")
	slug := sanitizeSlug(base)
	if version == "" {
		version = "latest"
	}
	return fmt.Sprintf("%s-%s@%s", slug, hash8, sanitizeVersion(version))
}

func sanitizeSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		return "pkg"
	}
	return out
}

func sanitizeVersion(v string) string {
	v = strings.ReplaceAll(v, "/", "_")
	v = strings.ReplaceAll(v, "\\", "_")
	return v
}

func choosePackageAlias(explicit, pkgName string, pt parsedTarget) string {
	if explicit != "" {
		return sanitizeSlug(explicit)
	}
	if pkgName != "" {
		return strings.ReplaceAll(sanitizeSlug(pkgName), "-", "_")
	}
	base := filepath.Base(pt.Source)
	if pt.Subpath != "" {
		base = filepath.Base(pt.Subpath)
	}
	return strings.ReplaceAll(sanitizeSlug(base), "-", "_")
}
