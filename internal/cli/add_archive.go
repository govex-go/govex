package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxArchiveBytes          = 100 << 20 // 100 MiB compressed download
	maxExtractedArchiveBytes = 256 << 20 // 256 MiB total decompressed bytes
)

func downloadAndExtractArchive(archiveURL, subpath, destDir string) error {
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(archiveURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, archiveURL)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxArchiveBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxArchiveBytes {
		return fmt.Errorf("archive exceeds %d MiB limit", maxArchiveBytes>>20)
	}

	stageDir, err := os.MkdirTemp(filepath.Dir(destDir), "stage-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)

	if strings.HasSuffix(strings.ToLower(archiveURL), ".zip") {
		if err := extractZipBytes(data, stageDir); err != nil {
			return err
		}
	} else {
		if err := extractTarGzBytes(data, stageDir); err != nil {
			return err
		}
	}

	// Unwrap single top-level wrapper directory (standard for GitHub/GitLab/Codeberg tarballs).
	root := stageDir
	if entries, err := os.ReadDir(stageDir); err == nil && len(entries) == 1 && entries[0].IsDir() {
		root = filepath.Join(stageDir, entries[0].Name())
	}
	if subpath != "" {
		var err error
		root, err = resolveSubpath(root, subpath)
		if err != nil {
			return err
		}
	}
	return copyDirContents(root, destDir)
}

func extractTarGzBytes(data []byte, destDir string) error {
	return extractTarGzBytesWithLimit(data, destDir, maxExtractedArchiveBytes)
}

func extractTarGzBytesWithLimit(data []byte, destDir string, maxBytes int64) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer gz.Close()

	remaining := maxBytes
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader || hdr.Typeflag == tar.TypeXHeader {
			continue
		}
		target, err := safeJoin(destDir, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode)&0o755|0o644)
			if err != nil {
				return err
			}
			n, copyErr := io.Copy(f, io.LimitReader(tr, remaining+1))
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if n > remaining {
				return fmt.Errorf("extracted archive exceeds %d byte limit", maxBytes)
			}
			if closeErr != nil {
				return closeErr
			}
			remaining -= n
		}
	}
}

func extractZipBytes(data []byte, destDir string) error {
	return extractZipBytesWithLimit(data, destDir, maxExtractedArchiveBytes)
}

func extractZipBytesWithLimit(data []byte, destDir string, maxBytes int64) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	remaining := maxBytes
	for _, f := range zr.File {
		target, err := safeJoin(destDir, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, remaining+1))
		rc.Close()
		outCloseErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if n > remaining {
			return fmt.Errorf("extracted archive exceeds %d byte limit", maxBytes)
		}
		if outCloseErr != nil {
			return outCloseErr
		}
		remaining -= n
	}
	return nil
}
