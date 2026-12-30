package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

func fetchPackageToDir(pt parsedTarget, destDir string) (resolvedVersion, commitSHA string, err error) {
	if pt.Kind == "archive" {
		if err := downloadAndExtractArchive(pt.ArchiveDownload, pt.Subpath, destDir); err != nil {
			return "", "", err
		}
		return pt.Version, "", nil
	}

	if pt.Kind == "forge" {
		if pt.Version == "" || pt.Version == "HEAD" {
			pt.Version = resolveForgeLatestVersion(pt)
		}
		for _, urlCandidate := range forgeArchiveURLs(pt, pt.Version) {
			if dlErr := downloadAndExtractArchive(urlCandidate, pt.Subpath, destDir); dlErr == nil {
				return pt.Version, "", nil
			}
		}
	}

	// Fallback to `git` if installed (for SSH/private repos or custom git hosts).
	gitURL := pt.Source
	if pt.Kind != "git" || (!strings.HasPrefix(gitURL, "git@") && !strings.HasPrefix(gitURL, "ssh://") && !strings.HasPrefix(gitURL, "http://") && !strings.HasPrefix(gitURL, "https://")) {
		gitURL = "https://" + gitURL
	}
	if _, lookErr := exec.LookPath("git"); lookErr != nil {
		return "", "", fmt.Errorf("failed to fetch %q via HTTP archive and 'git' is not installed (git is required for SSH/private repositories)", pt.Source)
	}
	return cloneGitSubpath(gitURL, pt.Version, pt.Subpath, destDir)
}

func resolveForgeLatestVersion(pt parsedTarget) string {
	var tagsURL, repoURL string
	switch pt.Host {
	case "github.com":
		// GitHub's archive endpoint accepts HEAD directly.
		tagsURL = "https://api.github.com/repos/" + pt.RepoPath + "/tags?per_page=1"
	case "gitlab.com":
		repoURL = "https://gitlab.com/api/v4/projects/" + url.PathEscape(pt.RepoPath)
		tagsURL = repoURL + "/repository/tags?per_page=1"
	case "codeberg.org":
		repoURL = "https://codeberg.org/api/v1/repos/" + pt.RepoPath
		tagsURL = repoURL + "/tags?limit=1"
	default:
		return "HEAD"
	}

	client := &http.Client{Timeout: 10 * time.Second}
	get := func(endpoint string, dst any) bool {
		resp, err := client.Get(endpoint)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(dst) == nil
	}

	// An explicit HEAD asks for the default branch even if tags exist.
	var tags []struct {
		Name string `json:"name"`
	}
	if pt.Version != "HEAD" && get(tagsURL, &tags) && len(tags) > 0 && tags[0].Name != "" {
		return tags[0].Name
	}
	var repo struct {
		DefaultBranch string `json:"default_branch"`
	}
	if repoURL != "" && get(repoURL, &repo) && repo.DefaultBranch != "" {
		return repo.DefaultBranch
	}
	return "HEAD"
}

func forgeArchiveURLs(pt parsedTarget, ver string) []string {
	switch pt.Host {
	case "github.com":
		if ver == "HEAD" {
			return []string{fmt.Sprintf("https://github.com/%s/archive/HEAD.tar.gz", pt.RepoPath)}
		}
		escaped := url.PathEscape(ver)
		return []string{
			fmt.Sprintf("https://github.com/%s/archive/refs/tags/%s.tar.gz", pt.RepoPath, escaped),
			fmt.Sprintf("https://github.com/%s/archive/refs/heads/%s.tar.gz", pt.RepoPath, escaped),
			fmt.Sprintf("https://github.com/%s/archive/%s.tar.gz", pt.RepoPath, escaped),
		}
	case "gitlab.com":
		// GitLab flattens slashes only in the archive filename.
		repo := path.Base(pt.RepoPath)
		suffix := url.PathEscape(strings.ReplaceAll(ver, "/", "-"))
		return []string{
			fmt.Sprintf("https://gitlab.com/%s/-/archive/%s/%s-%s.tar.gz", pt.RepoPath, url.PathEscape(ver), repo, suffix),
		}
	case "codeberg.org":
		return []string{
			fmt.Sprintf("https://codeberg.org/%s/archive/%s.tar.gz", pt.RepoPath, url.PathEscape(ver)),
		}
	}
	return nil
}

func isHexCommitSHA(s string) bool {
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func cloneGitSubpath(gitURL, version, subpath, destDir string) (resolvedVer, commitSHA string, err error) {
	trimmedURL := strings.TrimSpace(gitURL)
	if trimmedURL == "" || strings.HasPrefix(trimmedURL, "-") {
		return "", "", fmt.Errorf("unsafe git URL %q", gitURL)
	}
	if strings.HasPrefix(strings.TrimSpace(version), "-") {
		return "", "", fmt.Errorf("unsafe git version %q", version)
	}

	cloneDir, err := os.MkdirTemp(filepath.Dir(destDir), "git-clone-*")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(cloneDir)

	if isHexCommitSHA(version) {
		// Commit SHAs cannot be passed to `git clone --branch`; clone and check out the exact commit.
		cmd := exec.Command("git", "clone", "--", gitURL, cloneDir)
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", "", fmt.Errorf("git clone %s: %w (%s)", gitURL, err, strings.TrimSpace(string(out)))
		}
		co := exec.Command("git", "-C", cloneDir, "checkout", "--detach", version)
		if out, err := co.CombinedOutput(); err != nil {
			return "", "", fmt.Errorf("git checkout %s (%s): %w (%s)", version, gitURL, err, strings.TrimSpace(string(out)))
		}
	} else {
		args := []string{"clone", "--depth", "1"}
		if version != "" && version != "HEAD" && version != "latest" {
			args = append(args, "--branch", version)
		}
		args = append(args, "--", gitURL, cloneDir)
		cmd := exec.Command("git", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", "", fmt.Errorf("git clone %s: %w (%s)", gitURL, err, strings.TrimSpace(string(out)))
		}
	}

	shaCmd := exec.Command("git", "-C", cloneDir, "rev-parse", "HEAD")
	if shaOut, err := shaCmd.Output(); err == nil {
		commitSHA = strings.TrimSpace(string(shaOut))
	}
	if version == "" || version == "HEAD" || version == "latest" {
		if len(commitSHA) >= 12 {
			resolvedVer = commitSHA[:12]
		} else {
			resolvedVer = "HEAD"
		}
	} else {
		resolvedVer = version
	}

	_ = os.RemoveAll(filepath.Join(cloneDir, ".git"))
	srcRoot := cloneDir
	if subpath != "" {
		var err error
		srcRoot, err = resolveSubpath(cloneDir, subpath)
		if err != nil {
			return "", "", err
		}
	}
	if err := copyDirContents(srcRoot, destDir); err != nil {
		return "", "", err
	}
	return resolvedVer, commitSHA, nil
}
