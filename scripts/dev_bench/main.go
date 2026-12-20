// Command dev_bench times `govex dev` hot-reload until headless Chromium/Edge (or HTTP) shows the edit.
package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 4 {
		must(fmt.Errorf("usage: dev_bench <dir> <govex> <runs> [http|auto]"))
	}
	dir, govex := os.Args[1], os.Args[2]
	runs, err := strconv.Atoi(os.Args[3])
	must(err)
	const file, needle = "core/pages/Home.gox", "One file holds every route"
	target := dir + "/" + file
	orig, err := os.ReadFile(target)
	must(err)
	port := freePortPair()
	pageURL := fmt.Sprintf("http://127.0.0.1:%d/", port)
	dev := exec.Command(govex, "dev", dir, "--port", strconv.Itoa(port))
	must(dev.Start())
	defer stopProc(dev)
	wait(30*time.Second, func() bool { return httpHas(pageURL, needle) })

	browser := ""
	if len(os.Args) < 5 || os.Args[4] != "http" {
		if browser = os.Getenv("BROWSER"); browser == "" {
			for _, n := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge", "msedge", "chrome", `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`, `C:\Program Files\Google\Chrome\Application\chrome.exe`} {
				if p, err := exec.LookPath(n); err == nil {
					browser = p
					break
				}
			}
		}
	}
	label, check := "http-probe", func(s string, _ bool) bool { return httpHas(pageURL, s) }
	if browser != "" {
		prof, err := os.MkdirTemp("", "govex-cdp-*")
		must(err)
		defer os.RemoveAll(prof)
		label = "browser:" + browser[strings.LastIndexAny(browser, `/\`)+1:]
		eval, closeCDP := openCDP(browser, prof, pageURL)
		defer closeCDP()
		check = func(s string, conn bool) bool {
			tail := map[bool]string{true: "&&document.querySelector('#gox-root')?.dataset.goxState==='connected'"}[conn]
			return eval(fmt.Sprintf("Boolean(document.body&&document.body.innerText.includes(%q)%s)", s, tail))
		}
		wait(20*time.Second, func() bool { return check(needle, true) })
	}
	prev, samples := needle, make([]time.Duration, 0, runs)
	for i := range runs {
		if browser != "" {
			wait(10*time.Second, func() bool { return check(prev, true) })
		}
		marker := fmt.Sprintf("GoVex bench %d", i+1)
		t0 := time.Now()
		st, _ := os.Stat(target)
		must(os.WriteFile(target, bytes.Replace(orig, []byte(needle), []byte(marker), 1), 0o644))
		if ns, _ := os.Stat(target); st != nil && ns != nil && !ns.ModTime().After(st.ModTime()) {
			_ = os.Chtimes(target, st.ModTime().Add(time.Second), st.ModTime().Add(time.Second))
		}
		wait(20*time.Second, func() bool { return check(marker, false) })
		samples, prev = append(samples, time.Since(t0).Round(10*time.Millisecond)), marker
	}
	slices.Sort(samples)
	mid := samples[len(samples)/2]
	if len(samples)%2 == 0 {
		mid = (samples[len(samples)/2-1] + samples[len(samples)/2]) / 2
	}
	fmt.Printf("govex dev hot-reload (%s): median %.2fs (runs: %v)\n", label, mid.Seconds(), samples)
}

func openCDP(bin, profile, pageURL string) (func(string) bool, func()) {
	cmd := exec.Command(bin, "--headless=new", "--disable-gpu", "--no-sandbox", "--no-first-run", "--remote-debugging-port=0", "--user-data-dir="+profile, pageURL)
	stderr, err := cmd.StderrPipe()
	must(err)
	must(cmd.Start())
	var wsURL, pageWS string
	for sc := bufio.NewScanner(stderr); sc.Scan() && wsURL == ""; {
		_, wsURL, _ = strings.Cut(sc.Text(), "DevTools listening on ws://")
	}
	go io.Copy(io.Discard, stderr)
	resp, err := http.Get("http://" + strings.SplitN(strings.TrimSpace(wsURL), "/", 2)[0] + "/json/list")
	must(err)
	var ts []struct{ Type, WebSocketDebuggerUrl string }
	_ = json.NewDecoder(resp.Body).Decode(&ts)
	_ = resp.Body.Close()
	for _, t := range ts {
		if t.Type == "page" && t.WebSocketDebuggerUrl != "" {
			pageWS = strings.TrimPrefix(t.WebSocketDebuggerUrl, "ws://")
		}
	}
	phost, path, _ := strings.Cut(pageWS, "/")
	conn, err := net.DialTimeout("tcp", phost, 5*time.Second)
	must(err)
	fmt.Fprintf(conn, "GET /%s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: Z292ZXhkZXZiZW5jaDEyMw==\r\nSec-WebSocket-Version: 13\r\n\r\n", path, phost)
	br := bufio.NewReader(conn)
	if st, _ := br.ReadString('\n'); !strings.Contains(st, "101") {
		must(fmt.Errorf("cdp upgrade: %s", strings.TrimSpace(st)))
	}
	for l, err := br.ReadString('\n'); err == nil && l != "\r\n"; l, err = br.ReadString('\n') {
	}
	id := 0
	return func(expr string) bool {
		id++
		msg, _ := json.Marshal(map[string]any{"id": id, "method": "Runtime.evaluate", "params": map[string]any{"expression": expr, "returnByValue": true}})
		hdr := []byte{0x81, 0x80 | byte(len(msg))}
		if len(msg) >= 126 {
			hdr = []byte{0x81, 0x80 | 126, byte(len(msg) >> 8), byte(len(msg))}
		}
		for i := range msg {
			msg[i] ^= byte(i%4 + 1)
		}
		_, _ = conn.Write(append(append(hdr, 1, 2, 3, 4), msg...))
		for {
			var h [2]byte
			_, err := io.ReadFull(br, h[:])
			must(err)
			n := int64(h[1] & 0x7f)
			if n == 126 {
				var e [2]byte
				_, _ = io.ReadFull(br, e[:])
				n = int64(binary.BigEndian.Uint16(e[:]))
			}
			buf := make([]byte, n)
			_, _ = io.ReadFull(br, buf)
			var r struct {
				ID     int
				Result struct{ Result struct{ Value bool } }
			}
			if json.Unmarshal(buf, &r) == nil && r.ID == id {
				return r.Result.Result.Value
			}
		}
	}, func() { _ = conn.Close(); stopProc(cmd) }
}

func freePortPair() int {
	for range 20 {
		if l1, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
			p := l1.Addr().(*net.TCPAddr).Port
			l2, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p+1))
			_ = l1.Close()
			if err == nil {
				defer l2.Close()
				return p
			}
		}
	}
	must(fmt.Errorf("no free port pair"))
	return 0
}

func httpHas(u, s string) bool {
	resp, err := http.Get(u)
	if err != nil {
		return false
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK && strings.Contains(string(b), s)
}

func wait(d time.Duration, fn func() bool) {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if fn() {
			return
		}
	}
	must(fmt.Errorf("timed out after %s", d))
}

func stopProc(cmd *exec.Cmd) {
	if cmd.Process != nil && runtime.GOOS == "windows" {
		_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
	} else if cmd.Process != nil {
		_ = cmd.Process.Signal(os.Interrupt)
	}
	_ = cmd.Wait()
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "dev_bench:", err)
		os.Exit(1)
	}
}
