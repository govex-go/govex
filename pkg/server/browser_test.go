package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func findChrome() string {
	for _, name := range []string{
		"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
	} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

// The pages in testdata run client.js against a fake socket in a real browser and end with
// PASS or FAIL. They can also be opened by hand.
func TestBrowserPages(t *testing.T) {
	chrome := findChrome()
	if chrome == "" {
		t.Skip("Chrome is not installed")
	}
	pages, err := filepath.Glob("testdata/*.html")
	if err != nil || len(pages) == 0 {
		t.Fatalf("no pages in testdata: %v", err)
	}
	for _, page := range pages {
		t.Run(filepath.Base(page), func(t *testing.T) {
			t.Parallel()
			result := make(chan string, 1)
			mux := http.NewServeMux()
			mux.Handle("/", http.FileServer(http.Dir(".")))
			mux.HandleFunc("/client.js", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
				_, _ = w.Write(clientJS)
			})
			mux.HandleFunc("/page", func(w http.ResponseWriter, _ *http.Request) {
				body, err := os.ReadFile(page)
				if err != nil {
					t.Error(err)
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write(body)
				_, _ = io.WriteString(w, `<script>
  const report = setInterval(() => {
    const text = document.getElementById("result").textContent;
    if (text === "running") return;
    clearInterval(report);
    fetch("/result", { method: "POST", body: text });
  }, 20);
</script>`)
			})
			mux.HandleFunc("/result", func(_ http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				select {
				case result <- string(body):
				default:
				}
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()

			// Not t.TempDir: Chrome can hold on to its profile for a moment after it exits.
			profile, err := os.MkdirTemp("", "govex-chrome-")
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				for i := 0; i < 40 && os.RemoveAll(profile) != nil; i++ {
					time.Sleep(50 * time.Millisecond)
				}
			}()
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			cmd := exec.CommandContext(ctx, chrome, "--headless=new", "--disable-gpu", "--no-sandbox", "--no-first-run",
				"--user-data-dir="+profile, srv.URL+"/page")
			if err := cmd.Start(); err != nil {
				cancel()
				t.Fatal(err)
			}
			defer func() {
				cancel()
				_ = cmd.Wait()
			}()
			select {
			case text := <-result:
				if !strings.HasPrefix(text, "PASS") {
					t.Fatal(text)
				}
			case <-ctx.Done():
				t.Fatal("the page did not report a result within a minute")
			}
		})
	}
}
