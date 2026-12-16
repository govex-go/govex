package server

import (
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

// wsTestFrame is a frame written by the server side of a wsConn, as seen by a test client.
type wsTestFrame struct {
	fin     bool
	rsv     byte // RSV1-3 bits as they appear in the first header byte (0x40 = RSV1)
	opcode  byte
	lenCode byte // 7-bit length field: the length itself, 126 (16-bit) or 127 (64-bit)
	payload []byte
}

// wsTestFrameHeader encodes a client frame header (masked when mask is non-nil).
func wsTestFrameHeader(fin bool, opcode byte, length uint64, mask []byte) []byte {
	b0 := opcode
	if fin {
		b0 |= 0x80
	}
	var maskBit byte
	if mask != nil {
		maskBit = 0x80
	}
	hdr := []byte{b0}
	switch {
	case length < 126:
		hdr = append(hdr, maskBit|byte(length))
	case length <= 0xFFFF:
		hdr = append(hdr, maskBit|126)
		hdr = binary.BigEndian.AppendUint16(hdr, uint16(length))
	default:
		hdr = append(hdr, maskBit|127)
		hdr = binary.BigEndian.AppendUint64(hdr, length)
	}
	return append(hdr, mask...)
}

// wsTestClientFrame encodes a complete masked client-to-server frame.
func wsTestClientFrame(fin bool, opcode byte, payload []byte) []byte {
	mask := []byte{0x37, 0xFA, 0x21, 0x3D}
	frame := wsTestFrameHeader(fin, opcode, uint64(len(payload)), mask)
	for i, b := range payload {
		frame = append(frame, b^mask[i%4])
	}
	return frame
}

func readWSTestFrame(r io.Reader) (wsTestFrame, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return wsTestFrame{}, err
	}
	if hdr[1]&0x80 != 0 {
		return wsTestFrame{}, errors.New("server frame must not be masked")
	}
	f := wsTestFrame{fin: hdr[0]&0x80 != 0, rsv: hdr[0] & 0x70, opcode: hdr[0] & 0x0F, lenCode: hdr[1] & 0x7F}
	n := uint64(f.lenCode)
	switch f.lenCode {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return wsTestFrame{}, err
		}
		n = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return wsTestFrame{}, err
		}
		n = binary.BigEndian.Uint64(ext[:])
	}
	f.payload = make([]byte, n)
	_, err := io.ReadFull(r, f.payload)
	return f, err
}

// wsTestPeer connects a server-side wsConn to an in-memory client over net.Pipe.
// Frames the server writes are collected on frames.
type wsTestPeer struct {
	ws     *wsConn
	cli    net.Conn
	frames chan wsTestFrame
}

func newWSTestPeer(t *testing.T) *wsTestPeer {
	t.Helper()
	srvConn, cliConn := net.Pipe()
	t.Cleanup(func() {
		srvConn.Close()
		cliConn.Close()
	})
	p := &wsTestPeer{
		ws:     &wsConn{conn: srvConn, br: bufio.NewReader(srvConn)},
		cli:    cliConn,
		frames: make(chan wsTestFrame, 16),
	}
	go func() {
		defer close(p.frames)
		for {
			f, err := readWSTestFrame(cliConn)
			if err != nil {
				return
			}
			p.frames <- f
		}
	}()
	return p
}

// send writes raw bytes from the client in the background, since net.Pipe writes
// block until the server reads them.
func (p *wsTestPeer) send(chunks ...[]byte) {
	data := bytes.Join(chunks, nil)
	go func() { _, _ = p.cli.Write(data) }()
}

func (p *wsTestPeer) nextFrame(t *testing.T) wsTestFrame {
	t.Helper()
	select {
	case f, ok := <-p.frames:
		if !ok {
			t.Fatal("connection closed before the server wrote a frame")
		}
		return f
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for a server frame")
	}
	return wsTestFrame{}
}

func (p *wsTestPeer) readText(t *testing.T) ([]byte, error) {
	t.Helper()
	type result struct {
		msg []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		msg, err := p.ws.ReadText()
		done <- result{msg, err}
	}()
	select {
	case r := <-done:
		return r.msg, r.err
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ReadText")
	}
	return nil, nil
}

func TestUpgradeWebSocketHandshake(t *testing.T) {
	upgraded := make(chan *wsConn, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgradeWebSocket(w, r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		upgraded <- ws
	}))
	defer ts.Close()

	conn, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	// Sample key and expected accept value from RFC 6455 section 1.3.
	fmt.Fprintf(conn, "GET /ws HTTP/1.1\r\nHost: localhost\r\nUpgrade: WebSocket\r\nConnection: Upgrade\r\n"+
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n")

	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("read handshake response: %v", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101", resp.StatusCode)
	}
	if got := resp.Header.Get("Upgrade"); !strings.EqualFold(got, "websocket") {
		t.Errorf("Upgrade = %q, want websocket", got)
	}
	if got := resp.Header.Get("Connection"); !strings.EqualFold(got, "Upgrade") {
		t.Errorf("Connection = %q, want Upgrade", got)
	}
	if got, want := resp.Header.Get("Sec-WebSocket-Accept"), "s3pPLMBiTxaQ9kYGzzhZRbK+xOo="; got != want {
		t.Errorf("Sec-WebSocket-Accept = %q, want %q", got, want)
	}

	var ws *wsConn
	select {
	case ws = <-upgraded:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not return a connection")
	}
	defer ws.Close()

	// The hijacked connection carries frames in both directions.
	if _, err := conn.Write(wsTestClientFrame(true, 0x1, []byte("hello"))); err != nil {
		t.Fatalf("write frame: %v", err)
	}
	msg, err := ws.ReadText()
	if err != nil || string(msg) != "hello" {
		t.Fatalf("ReadText() = %q, %v; want \"hello\", nil", msg, err)
	}
	if err := ws.WriteText([]byte("world")); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	f, err := readWSTestFrame(br)
	if err != nil {
		t.Fatalf("read server frame: %v", err)
	}
	if !f.fin || f.opcode != 0x1 || string(f.payload) != "world" {
		t.Fatalf("server frame = %+v, want final text frame \"world\"", f)
	}
}

func TestUpgradeWebSocketRejectsMalformedUpgrade(t *testing.T) {
	tests := []struct {
		name    string
		upgrade string
		key     string
		wantErr string
	}{
		{name: "missing Upgrade header", key: "dGhlIHNhbXBsZSBub25jZQ==", wantErr: "Upgrade"},
		{name: "wrong Upgrade protocol", upgrade: "h2c", key: "dGhlIHNhbXBsZSBub25jZQ==", wantErr: "Upgrade"},
		{name: "missing Sec-WebSocket-Key", upgrade: "websocket", wantErr: "Sec-WebSocket-Key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/ws", nil)
			if tt.upgrade != "" {
				r.Header.Set("Upgrade", tt.upgrade)
			}
			r.Header.Set("Connection", "Upgrade")
			if tt.key != "" {
				r.Header.Set("Sec-WebSocket-Key", tt.key)
			}
			r.Header.Set("Sec-WebSocket-Version", "13")

			ws, err := upgradeWebSocket(httptest.NewRecorder(), r)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("upgradeWebSocket() error = %v, want error mentioning %q", err, tt.wantErr)
			}
			if ws != nil {
				t.Fatal("upgradeWebSocket() returned a connection for a malformed upgrade")
			}
		})
	}

	t.Run("response writer without hijack support", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/ws", nil)
		r.Header.Set("Upgrade", "websocket")
		r.Header.Set("Connection", "Upgrade")
		r.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		r.Header.Set("Sec-WebSocket-Version", "13")

		_, err := upgradeWebSocket(httptest.NewRecorder(), r)
		if err == nil || !strings.Contains(err.Error(), "hijacking") {
			t.Fatalf("upgradeWebSocket() error = %v, want hijacking error", err)
		}
	})
}

func TestWSReadTextSingleFrame(t *testing.T) {
	p := newWSTestPeer(t)
	p.send(wsTestClientFrame(true, 0x1, []byte("Hello")))

	msg, err := p.readText(t)
	if err != nil || string(msg) != "Hello" {
		t.Fatalf("ReadText() = %q, %v; want \"Hello\", nil", msg, err)
	}
}

func TestWSReadTextEmptyFrame(t *testing.T) {
	p := newWSTestPeer(t)
	p.send(wsTestClientFrame(true, 0x1, nil))

	msg, err := p.readText(t)
	if err != nil || len(msg) != 0 {
		t.Fatalf("ReadText() = %q, %v; want empty message, nil", msg, err)
	}
}

func TestWSReadTextUnmasksRFCExample(t *testing.T) {
	p := newWSTestPeer(t)
	// RFC 6455 section 5.7: a single-frame masked text message containing "Hello".
	p.send([]byte{0x81, 0x85, 0x37, 0xfa, 0x21, 0x3d, 0x7f, 0x9f, 0x4d, 0x51, 0x58})

	msg, err := p.readText(t)
	if err != nil || string(msg) != "Hello" {
		t.Fatalf("ReadText() = %q, %v; want \"Hello\", nil", msg, err)
	}
}

func TestWSReadTextFragmentedMessage(t *testing.T) {
	p := newWSTestPeer(t)
	p.send(
		wsTestClientFrame(false, 0x1, []byte("Hel")),
		wsTestClientFrame(false, 0x0, []byte("lo, ")),
		wsTestClientFrame(true, 0x0, []byte("world")),
	)

	msg, err := p.readText(t)
	if err != nil || string(msg) != "Hello, world" {
		t.Fatalf("ReadText() = %q, %v; want \"Hello, world\", nil", msg, err)
	}
}

func TestWSReadTextPingBetweenFragments(t *testing.T) {
	p := newWSTestPeer(t)
	// RFC 6455 section 5.4: control frames may be injected in the middle of a fragmented message.
	p.send(
		wsTestClientFrame(false, 0x1, []byte("frag")),
		wsTestClientFrame(true, 0x9, []byte("beat")),
		wsTestClientFrame(true, 0x0, []byte("mented")),
	)

	msg, err := p.readText(t)
	if err != nil || string(msg) != "fragmented" {
		t.Fatalf("ReadText() = %q, %v; want \"fragmented\", nil", msg, err)
	}
	f := p.nextFrame(t)
	if !f.fin || f.opcode != 0xA || string(f.payload) != "beat" {
		t.Fatalf("reply to ping = %+v, want final pong echoing \"beat\"", f)
	}
}

func TestWSReadTextExtendedPayloadLengths(t *testing.T) {
	for _, n := range []int{125, 126, 1000, 65535, 65536, 200 << 10, wsMaxFrameSize} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			payload := bytes.Repeat([]byte("abcdefghijklm"), n/13+1)[:n]
			p := newWSTestPeer(t)
			p.send(wsTestClientFrame(true, 0x1, payload))

			msg, err := p.readText(t)
			if err != nil {
				t.Fatalf("ReadText() error = %v", err)
			}
			if !bytes.Equal(msg, payload) {
				t.Fatalf("ReadText() returned %d bytes that differ from the %d bytes sent", len(msg), n)
			}
		})
	}
}

func TestWSWriteTextExtendedPayloadLengths(t *testing.T) {
	tests := []struct {
		n           int
		wantLenCode byte
	}{
		{0, 0},
		{125, 125},
		{126, 126},
		{65535, 126},
		{65536, 127},
		{wsMaxFrameSize + 1, 127},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.n), func(t *testing.T) {
			payload := bytes.Repeat([]byte{'x'}, tt.n)
			p := newWSTestPeer(t)
			errCh := make(chan error, 1)
			go func() { errCh <- p.ws.WriteText(payload) }()

			f := p.nextFrame(t)
			if err := <-errCh; err != nil {
				t.Fatalf("WriteText() error = %v", err)
			}
			if !f.fin || f.opcode != 0x1 {
				t.Fatalf("frame fin=%v opcode=%#x, want final text frame", f.fin, f.opcode)
			}
			if f.lenCode != tt.wantLenCode {
				t.Fatalf("7-bit length field = %d, want %d", f.lenCode, tt.wantLenCode)
			}
			if !bytes.Equal(f.payload, payload) {
				t.Fatalf("payload of %d bytes differs from the %d bytes written", len(f.payload), tt.n)
			}
		})
	}
}

func TestWSWritePing(t *testing.T) {
	p := newWSTestPeer(t)
	errCh := make(chan error, 1)
	go func() { errCh <- p.ws.WritePing() }()

	f := p.nextFrame(t)
	if err := <-errCh; err != nil {
		t.Fatalf("WritePing() error = %v", err)
	}
	if !f.fin || f.opcode != 0x9 || len(f.payload) != 0 {
		t.Fatalf("frame = %+v, want empty final ping", f)
	}
}

func TestWSReadTextPingRepliesWithPong(t *testing.T) {
	p := newWSTestPeer(t)
	p.send(
		wsTestClientFrame(true, 0x9, []byte("are you there")),
		wsTestClientFrame(true, 0x1, []byte("after ping")),
	)

	msg, err := p.readText(t)
	if err != nil || string(msg) != "after ping" {
		t.Fatalf("ReadText() = %q, %v; want \"after ping\", nil", msg, err)
	}
	f := p.nextFrame(t)
	if !f.fin || f.opcode != 0xA || string(f.payload) != "are you there" {
		t.Fatalf("reply to ping = %+v, want final pong echoing the ping payload", f)
	}
}

func TestWSReadTextIgnoresUnsolicitedPong(t *testing.T) {
	p := newWSTestPeer(t)
	p.send(
		wsTestClientFrame(true, 0xA, []byte("unsolicited")),
		wsTestClientFrame(true, 0x1, []byte("data")),
	)

	msg, err := p.readText(t)
	if err != nil || string(msg) != "data" {
		t.Fatalf("ReadText() = %q, %v; want \"data\", nil", msg, err)
	}
	select {
	case f := <-p.frames:
		t.Fatalf("server replied to a pong with %+v", f)
	default:
	}
}

func TestWSReadTextCloseFrame(t *testing.T) {
	p := newWSTestPeer(t)
	p.send(wsTestClientFrame(true, 0x8, []byte{0x03, 0xE8})) // 1000 normal closure

	msg, err := p.readText(t)
	if !errors.Is(err, io.EOF) || msg != nil {
		t.Fatalf("ReadText() = %q, %v; want nil, io.EOF", msg, err)
	}
	f := p.nextFrame(t)
	if !f.fin || f.opcode != 0x8 {
		t.Fatalf("reply to close = %+v, want final close frame", f)
	}
}

func TestWSReadTextUnmaskedFrameClosesWithProtocolError(t *testing.T) {
	p := newWSTestPeer(t)
	p.send([]byte{0x81, 0x02, 'h', 'i'})

	_, err := p.readText(t)
	if err == nil || !strings.Contains(err.Error(), "unmasked") {
		t.Fatalf("ReadText() error = %v, want unmasked client frame error", err)
	}
	f := p.nextFrame(t)
	if f.opcode != 0x8 || !bytes.Equal(f.payload, []byte{0x03, 0xEA}) {
		t.Fatalf("server frame = %+v, want close with status 1002 (protocol error)", f)
	}
}

func TestWSReadTextRejectsOversizedPayload(t *testing.T) {
	mask := []byte{1, 2, 3, 4}
	tests := []struct {
		name   string
		frames [][]byte
	}{
		{
			name:   "64-bit length one byte over the limit",
			frames: [][]byte{wsTestFrameHeader(true, 0x1, wsMaxFrameSize+1, mask)},
		},
		{
			name:   "64-bit length with the high bit set",
			frames: [][]byte{wsTestFrameHeader(true, 0x1, 1<<63, mask)},
		},
		{
			name:   "maximum 64-bit length",
			frames: [][]byte{wsTestFrameHeader(true, 0x1, ^uint64(0), mask)},
		},
		{
			name:   "oversized ping",
			frames: [][]byte{wsTestFrameHeader(true, 0x9, wsMaxFrameSize+1, mask)},
		},
		{
			name: "fragments that together exceed the limit",
			frames: [][]byte{
				wsTestClientFrame(false, 0x1, bytes.Repeat([]byte{'a'}, wsMaxFrameSize/2+1)),
				wsTestFrameHeader(true, 0x0, wsMaxFrameSize/2, mask),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newWSTestPeer(t)
			// Only the header of the oversized frame is sent: the server must reject it
			// before trying to read (or allocate) its payload.
			p.send(tt.frames...)

			msg, err := p.readText(t)
			if err == nil || !strings.Contains(err.Error(), "frame too large") {
				t.Fatalf("ReadText() = %d bytes, %v; want frame too large error", len(msg), err)
			}
		})
	}
}

func TestUpgradeWebSocketStrictHandshake(t *testing.T) {
	tests := []struct {
		name    string
		method  string
		headers map[string]string
		wantErr string
		wantVer string
	}{
		{
			name:   "non-GET method",
			method: http.MethodPost,
			headers: map[string]string{
				"Upgrade":               "websocket",
				"Connection":            "Upgrade",
				"Sec-WebSocket-Version": "13",
				"Sec-WebSocket-Key":     "dGhlIHNhbXBsZSBub25jZQ==",
			},
			wantErr: "method",
		},
		{
			name:   "missing Connection header",
			method: http.MethodGet,
			headers: map[string]string{
				"Upgrade":               "websocket",
				"Sec-WebSocket-Version": "13",
				"Sec-WebSocket-Key":     "dGhlIHNhbXBsZSBub25jZQ==",
			},
			wantErr: "Connection",
		},
		{
			name:   "wrong Connection header",
			method: http.MethodGet,
			headers: map[string]string{
				"Upgrade":               "websocket",
				"Connection":            "keep-alive",
				"Sec-WebSocket-Version": "13",
				"Sec-WebSocket-Key":     "dGhlIHNhbXBsZSBub25jZQ==",
			},
			wantErr: "Connection",
		},
		{
			name:   "missing Sec-WebSocket-Version",
			method: http.MethodGet,
			headers: map[string]string{
				"Upgrade":           "websocket",
				"Connection":        "Upgrade",
				"Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ==",
			},
			wantErr: "Sec-WebSocket-Version",
			wantVer: "13",
		},
		{
			name:   "wrong Sec-WebSocket-Version",
			method: http.MethodGet,
			headers: map[string]string{
				"Upgrade":               "websocket",
				"Connection":            "Upgrade",
				"Sec-WebSocket-Version": "8",
				"Sec-WebSocket-Key":     "dGhlIHNhbXBsZSBub25jZQ==",
			},
			wantErr: "Sec-WebSocket-Version",
			wantVer: "13",
		},
		{
			name:   "non-base64 Sec-WebSocket-Key",
			method: http.MethodGet,
			headers: map[string]string{
				"Upgrade":               "websocket",
				"Connection":            "Upgrade",
				"Sec-WebSocket-Version": "13",
				"Sec-WebSocket-Key":     "not-base64",
			},
			wantErr: "Sec-WebSocket-Key",
		},
		{
			name:   "wrong-length Sec-WebSocket-Key",
			method: http.MethodGet,
			headers: map[string]string{
				"Upgrade":               "websocket",
				"Connection":            "Upgrade",
				"Sec-WebSocket-Version": "13",
				"Sec-WebSocket-Key":     "c2hvcnQ=",
			},
			wantErr: "Sec-WebSocket-Key",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, "/ws", nil)
			for k, v := range tt.headers {
				r.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			ws, err := upgradeWebSocket(rec, r)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("upgradeWebSocket() error = %v, want error mentioning %q", err, tt.wantErr)
			}
			if ws != nil {
				t.Fatal("upgradeWebSocket() returned a connection on invalid handshake")
			}
			if tt.wantVer != "" && rec.Header().Get("Sec-WebSocket-Version") != tt.wantVer {
				t.Fatalf("Sec-WebSocket-Version = %q, want %q", rec.Header().Get("Sec-WebSocket-Version"), tt.wantVer)
			}
		})
	}

	t.Run("accepts multi-token Connection header", func(t *testing.T) {
		upgraded := make(chan *wsConn, 1)
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ws, err := upgradeWebSocket(w, r)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			upgraded <- ws
		}))
		defer ts.Close()

		conn, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()

		fmt.Fprintf(conn, "GET /ws HTTP/1.1\r\nHost: localhost\r\nUpgrade: websocket\r\nConnection: keep-alive, Upgrade\r\n"+
			"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n")
		resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatalf("read handshake response: %v", err)
		}
		if resp.StatusCode != http.StatusSwitchingProtocols {
			t.Fatalf("status = %d, want 101", resp.StatusCode)
		}
		select {
		case ws := <-upgraded:
			ws.Close()
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for upgraded wsConn")
		}
	})
}

func TestWSReadTextRejectsInvalidControlFrames(t *testing.T) {
	mask := []byte{1, 2, 3, 4}
	tests := []struct {
		name    string
		frame   []byte
		wantErr string
	}{
		{name: "126-byte ping", frame: wsTestFrameHeader(true, 0x9, 126, mask), wantErr: "control frame too large"},
		{name: "126-byte close", frame: wsTestFrameHeader(true, 0x8, 126, mask), wantErr: "control frame too large"},
		{name: "126-byte pong", frame: wsTestFrameHeader(true, 0xA, 126, mask), wantErr: "control frame too large"},
		{name: "fragmented ping", frame: wsTestFrameHeader(false, 0x9, 2, mask), wantErr: "fragmented control frame"},
		{name: "fragmented close", frame: wsTestFrameHeader(false, 0x8, 2, mask), wantErr: "fragmented control frame"},
		{name: "fragmented pong", frame: wsTestFrameHeader(false, 0xA, 0, mask), wantErr: "fragmented control frame"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newWSTestPeer(t)
			p.send(tt.frame)

			_, err := p.readText(t)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ReadText() error = %v, want %q", err, tt.wantErr)
			}
			f := p.nextFrame(t)
			if f.opcode != 0x8 || !bytes.Equal(f.payload, []byte{0x03, 0xEA}) {
				t.Fatalf("server frame = %+v, want close 1002", f)
			}
		})
	}
}

func TestWSReadTextRateLimitsAllNonCloseFrames(t *testing.T) {
	var pings, continuation [][]byte
	for i := 0; i < 20; i++ {
		pings = append(pings, wsTestClientFrame(true, 0x9, []byte("p")))
		continuation = append(continuation, wsTestClientFrame(false, 0x0, nil))
	}
	fragmentFlood := append([][]byte{wsTestClientFrame(false, 0x1, []byte("Hel"))}, continuation...)
	fragmentFlood = append(fragmentFlood, wsTestClientFrame(true, 0x0, []byte("lo")))
	var manyFragments [][]byte
	manyFragments = append(manyFragments, wsTestClientFrame(false, 0x1, []byte("a")))
	for i := 0; i < 1100; i++ {
		manyFragments = append(manyFragments, wsTestClientFrame(false, 0x0, nil))
	}
	manyFragments = append(manyFragments, wsTestClientFrame(true, 0x0, []byte("b")))

	tests := []struct {
		name    string
		limit   int
		frames  [][]byte
		wantErr string
	}{
		{name: "ping flood", limit: 5, frames: append(pings, wsTestClientFrame(true, 0x1, []byte("Hello"))), wantErr: "event rate limit exceeded"},
		{name: "continuation flood", limit: 5, frames: fragmentFlood, wantErr: "event rate limit exceeded"},
		{name: "unbounded fragment count", frames: manyFragments, wantErr: "too many fragments"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newWSTestPeer(t)
			p.ws.SetLimits(0, tt.limit, tt.limit)
			p.send(tt.frames...)

			msg, err := p.readText(t)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ReadText() = %q, %v; want error containing %q", msg, err, tt.wantErr)
			}
		})
	}
}

func TestWSReadTextRejectsRSVAndInvalidOpcodes(t *testing.T) {
	t.Run("non-zero RSV bits", func(t *testing.T) {
		for _, rsv := range []byte{0x40, 0x20, 0x10} {
			t.Run(fmt.Sprintf("%#x", rsv), func(t *testing.T) {
				p := newWSTestPeer(t)
				frame := wsTestClientFrame(true, 0x1|rsv, []byte("hi"))
				p.send(frame)

				_, err := p.readText(t)
				if err == nil || !strings.Contains(err.Error(), "RSV") {
					t.Fatalf("ReadText() error = %v, want RSV error", err)
				}
				f := p.nextFrame(t)
				if f.opcode != 0x8 || !bytes.Equal(f.payload, []byte{0x03, 0xEA}) {
					t.Fatalf("server frame = %+v, want close 1002", f)
				}
			})
		}
	})

	t.Run("binary opcode returns 1003", func(t *testing.T) {
		p := newWSTestPeer(t)
		p.send(wsTestClientFrame(true, 0x2, []byte{1, 2, 3}))

		_, err := p.readText(t)
		if err == nil || !strings.Contains(err.Error(), "binary") {
			t.Fatalf("ReadText() error = %v, want binary opcode error", err)
		}
		f := p.nextFrame(t)
		if f.opcode != 0x8 || !bytes.Equal(f.payload, []byte{0x03, 0xEB}) {
			t.Fatalf("server frame = %+v, want close 1003", f)
		}
	})

	t.Run("reserved opcodes return 1002", func(t *testing.T) {
		for _, op := range []byte{0x3, 0x7, 0xB, 0xF} {
			t.Run(fmt.Sprintf("%#x", op), func(t *testing.T) {
				p := newWSTestPeer(t)
				p.send(wsTestClientFrame(true, op, nil))

				_, err := p.readText(t)
				if err == nil || !strings.Contains(err.Error(), "reserved opcode") {
					t.Fatalf("ReadText() error = %v, want reserved opcode error", err)
				}
				f := p.nextFrame(t)
				if f.opcode != 0x8 || !bytes.Equal(f.payload, []byte{0x03, 0xEA}) {
					t.Fatalf("server frame = %+v, want close 1002", f)
				}
			})
		}
	})
}

func TestWSReadTextFragmentationValidation(t *testing.T) {
	t.Run("unexpected continuation frame final", func(t *testing.T) {
		p := newWSTestPeer(t)
		p.send(wsTestClientFrame(true, 0x0, []byte("orphan")))

		_, err := p.readText(t)
		if err == nil || !strings.Contains(err.Error(), "unexpected continuation") {
			t.Fatalf("ReadText() error = %v, want unexpected continuation error", err)
		}
		f := p.nextFrame(t)
		if f.opcode != 0x8 || !bytes.Equal(f.payload, []byte{0x03, 0xEA}) {
			t.Fatalf("server frame = %+v, want close 1002", f)
		}
	})

	t.Run("unexpected continuation frame non-final", func(t *testing.T) {
		p := newWSTestPeer(t)
		p.send(wsTestClientFrame(false, 0x0, []byte("orphan")))

		_, err := p.readText(t)
		if err == nil || !strings.Contains(err.Error(), "unexpected continuation") {
			t.Fatalf("ReadText() error = %v, want unexpected continuation error", err)
		}
		f := p.nextFrame(t)
		if f.opcode != 0x8 || !bytes.Equal(f.payload, []byte{0x03, 0xEA}) {
			t.Fatalf("server frame = %+v, want close 1002", f)
		}
	})

	t.Run("new text frame mid-fragmentation", func(t *testing.T) {
		p := newWSTestPeer(t)
		p.send(
			wsTestClientFrame(false, 0x1, []byte("start")),
			wsTestClientFrame(true, 0x1, []byte("interleaved")),
		)

		_, err := p.readText(t)
		if err == nil || !strings.Contains(err.Error(), "fragmentation") {
			t.Fatalf("ReadText() error = %v, want fragmentation error", err)
		}
		f := p.nextFrame(t)
		if f.opcode != 0x8 || !bytes.Equal(f.payload, []byte{0x03, 0xEA}) {
			t.Fatalf("server frame = %+v, want close 1002", f)
		}
	})

	t.Run("empty initial fragment followed by final continuation", func(t *testing.T) {
		p := newWSTestPeer(t)
		p.send(
			wsTestClientFrame(false, 0x1, nil),
			wsTestClientFrame(true, 0x0, []byte("ok")),
		)

		msg, err := p.readText(t)
		if err != nil || string(msg) != "ok" {
			t.Fatalf("ReadText() = %q, %v; want \"ok\", nil", msg, err)
		}
	})
}

// deflateTestMessage compresses data the way an RFC 7692 client does: one raw
// DEFLATE stream ended with a sync flush whose 0x00 0x00 0xff 0xff tail is removed.
func deflateTestMessage(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	fw, err := flate.NewWriter(&buf, flate.BestCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := fw.Flush(); err != nil {
		t.Fatal(err)
	}
	out := buf.Bytes()
	if !bytes.HasSuffix(out, []byte{0x00, 0x00, 0xff, 0xff}) {
		t.Fatalf("flush did not end with an empty stored block: % x", out)
	}
	return out[:len(out)-4]
}

// inflateTestMessage reverses deflateTestMessage, as a browser does for server frames.
func inflateTestMessage(t *testing.T, payload []byte) []byte {
	t.Helper()
	data := append(append([]byte{}, payload...), 0x00, 0x00, 0xff, 0xff, 0x01, 0x00, 0x00, 0xff, 0xff)
	out, err := io.ReadAll(flate.NewReader(bytes.NewReader(data)))
	if err != nil {
		t.Fatalf("inflate server payload: %v", err)
	}
	return out
}

// wsTestHandshake upgrades a real TCP connection with the given
// Sec-WebSocket-Extensions offer and returns both ends.
func wsTestHandshake(t *testing.T, allowDeflate bool, extensions string) (*wsConn, *http.Response, net.Conn, *bufio.Reader) {
	t.Helper()
	upgraded := make(chan *wsConn, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgradeWebSocketExt(w, r, allowDeflate)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		upgraded <- ws
	}))
	t.Cleanup(ts.Close)

	conn, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	extHdr := ""
	if extensions != "" {
		extHdr = "Sec-WebSocket-Extensions: " + extensions + "\r\n"
	}
	fmt.Fprintf(conn, "GET /ws HTTP/1.1\r\nHost: localhost\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n%s\r\n", extHdr)

	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("read handshake response: %v", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101", resp.StatusCode)
	}
	select {
	case ws := <-upgraded:
		t.Cleanup(func() { ws.Close() })
		return ws, resp, conn, br
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not return a connection")
	}
	return nil, nil, nil, nil
}

func TestPermessageDeflateNegotiation(t *testing.T) {
	const accepted = "permessage-deflate; server_no_context_takeover; client_no_context_takeover"
	tests := []struct {
		name  string
		allow bool
		offer string
		want  string // accepted Sec-WebSocket-Extensions value; "" means declined
	}{
		{name: "plain offer", allow: true, offer: "permessage-deflate", want: accepted},
		// RFC 7692 section 7.1.2.2: the server may omit client_max_window_bits.
		{name: "browser offer", allow: true, offer: "permessage-deflate; client_max_window_bits", want: accepted},
		// RFC 7692 section 7.1.2.1: accepting server_max_window_bits means echoing it.
		{name: "server window 15", allow: true, offer: "permessage-deflate; server_max_window_bits=15", want: accepted + "; server_max_window_bits=15"},
		{name: "quoted server window 15", allow: true, offer: `permessage-deflate; server_max_window_bits="15"`, want: accepted + "; server_max_window_bits=15"},
		{name: "all parameters", allow: true, offer: "permessage-deflate; server_no_context_takeover; client_no_context_takeover; server_max_window_bits=15; client_max_window_bits=10", want: accepted + "; server_max_window_bits=15"},
		{name: "quoted value", allow: true, offer: `permessage-deflate; client_max_window_bits="12"`, want: accepted},
		{name: "case-insensitive name", allow: true, offer: "Permessage-Deflate", want: accepted},
		{name: "fallback to second offer", allow: true, offer: "permessage-deflate; server_max_window_bits=10, permessage-deflate", want: accepted},
		{name: "fallback keeps per-offer response", allow: true, offer: "permessage-deflate; server_max_window_bits=10, permessage-deflate; server_max_window_bits=15", want: accepted + "; server_max_window_bits=15"},
		{name: "after unknown extension", allow: true, offer: "x-webkit-deflate-frame, permessage-deflate", want: accepted},
		{name: "not offered", allow: true, offer: ""},
		{name: "unknown extension only", allow: true, offer: "x-webkit-deflate-frame"},
		{name: "small server window", allow: true, offer: "permessage-deflate; server_max_window_bits=10"},
		{name: "server window without value", allow: true, offer: "permessage-deflate; server_max_window_bits"},
		{name: "invalid client window", allow: true, offer: "permessage-deflate; client_max_window_bits=16"},
		{name: "unknown parameter", allow: true, offer: "permessage-deflate; foo=1"},
		{name: "duplicate parameter", allow: true, offer: "permessage-deflate; server_no_context_takeover; server_no_context_takeover"},
		{name: "flag with value", allow: true, offer: "permessage-deflate; server_no_context_takeover=1"},
		{name: "disabled on server", allow: false, offer: "permessage-deflate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ws, resp, _, _ := wsTestHandshake(t, tt.allow, tt.offer)
			got := resp.Header.Values("Sec-WebSocket-Extensions")
			if tt.want != "" {
				if len(got) != 1 || got[0] != tt.want {
					t.Fatalf("Sec-WebSocket-Extensions = %q, want [%q]", got, tt.want)
				}
				if strings.Contains(got[0], "client_max_window_bits") {
					t.Fatalf("Sec-WebSocket-Extensions = %q, want no client_max_window_bits", got[0])
				}
			} else if len(got) != 0 {
				t.Fatalf("Sec-WebSocket-Extensions = %q, want none", got)
			}
			if wantOK := tt.want != ""; ws.deflate != wantOK {
				t.Fatalf("wsConn.deflate = %v, want %v", ws.deflate, wantOK)
			}
		})
	}
}

func TestPermessageDeflateRoundTrip(t *testing.T) {
	ws, _, conn, br := wsTestHandshake(t, true, "permessage-deflate; client_max_window_bits")

	// Client -> server: a compressed message with RSV1 set is inflated by ReadText.
	in := []byte(strings.Repeat(`{"type":"event","id":"btn_1","args":[]}`, 50))
	if _, err := conn.Write(wsTestClientFrame(true, 0x1|0x40, deflateTestMessage(t, in))); err != nil {
		t.Fatalf("write frame: %v", err)
	}
	got, err := ws.ReadText()
	if err != nil || !bytes.Equal(got, in) {
		t.Fatalf("ReadText() = %d bytes, %v; want the original %d bytes", len(got), err, len(in))
	}

	// An uncompressed message (RSV1 clear) is still accepted on a deflate connection.
	if _, err := conn.Write(wsTestClientFrame(true, 0x1, []byte("plain"))); err != nil {
		t.Fatalf("write frame: %v", err)
	}
	if got, err := ws.ReadText(); err != nil || string(got) != "plain" {
		t.Fatalf("ReadText() = %q, %v; want \"plain\"", got, err)
	}

	// Server -> client: repeated HTML patches are sent compressed with RSV1 set.
	out := []byte(strings.Repeat(`<div class="card"><span class="title">Item</span></div>`, 200))
	for i := 0; i < 2; i++ { // no context takeover: every message inflates on its own
		errCh := make(chan error, 1)
		go func() { errCh <- ws.WriteText(out) }()
		f, err := readWSTestFrame(br)
		if err != nil {
			t.Fatalf("read server frame: %v", err)
		}
		if err := <-errCh; err != nil {
			t.Fatalf("WriteText() error = %v", err)
		}
		if !f.fin || f.opcode != 0x1 || f.rsv != 0x40 {
			t.Fatalf("server frame fin=%v opcode=%#x rsv=%#x, want final text frame with RSV1", f.fin, f.opcode, f.rsv)
		}
		if len(f.payload) >= len(out)/4 {
			t.Fatalf("compressed payload = %d bytes for %d input bytes, want under a quarter", len(f.payload), len(out))
		}
		if got := inflateTestMessage(t, f.payload); !bytes.Equal(got, out) {
			t.Fatalf("inflated server payload differs from the original (%d vs %d bytes)", len(got), len(out))
		}
	}

	// A message that does not shrink is sent uncompressed with RSV1 clear.
	errCh := make(chan error, 1)
	go func() { errCh <- ws.WriteText([]byte("ok")) }()
	f, err := readWSTestFrame(br)
	if err != nil || <-errCh != nil {
		t.Fatalf("read short frame: %v", err)
	}
	if f.rsv != 0 || string(f.payload) != "ok" {
		t.Fatalf("short frame rsv=%#x payload=%q, want uncompressed \"ok\"", f.rsv, f.payload)
	}
}

func TestPermessageDeflateNotNegotiatedSendsPlainFrames(t *testing.T) {
	ws, _, _, br := wsTestHandshake(t, false, "permessage-deflate")
	out := []byte(strings.Repeat("<li>row</li>", 200))
	errCh := make(chan error, 1)
	go func() { errCh <- ws.WriteText(out) }()
	f, err := readWSTestFrame(br)
	if err != nil || <-errCh != nil {
		t.Fatalf("read server frame: %v", err)
	}
	if f.rsv != 0 || !bytes.Equal(f.payload, out) {
		t.Fatalf("server frame rsv=%#x len=%d, want uncompressed %d bytes", f.rsv, len(f.payload), len(out))
	}
}

func TestPermessageDeflateFragmentedMessage(t *testing.T) {
	p := newWSTestPeer(t)
	p.ws.deflate = true
	in := []byte(strings.Repeat("fragmented compressed message ", 40))
	c := deflateTestMessage(t, in)
	half := len(c) / 2
	p.send(
		wsTestClientFrame(false, 0x1|0x40, c[:half]),
		wsTestClientFrame(true, 0x9, []byte("ping")),
		wsTestClientFrame(true, 0x0, c[half:]),
	)
	got, err := p.readText(t)
	if err != nil || !bytes.Equal(got, in) {
		t.Fatalf("ReadText() = %q, %v; want the original message", got, err)
	}
	if f := p.nextFrame(t); f.opcode != 0xA {
		t.Fatalf("server frame = %+v, want pong", f)
	}
}

func TestPermessageDeflateEmptyMessage(t *testing.T) {
	tests := []struct {
		name    string
		payload []byte
	}{
		{name: "zero-length payload", payload: nil},
		{name: "empty stored block", payload: []byte{0x00}}, // RFC 7692 section 7.2.3.6
		{name: "compress/flate output", payload: deflateTestMessage(t, nil)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newWSTestPeer(t)
			p.ws.deflate = true
			p.send(wsTestClientFrame(true, 0x1|0x40, tt.payload))
			got, err := p.readText(t)
			if err != nil || len(got) != 0 {
				t.Fatalf("ReadText() = %q, %v; want an empty message", got, err)
			}
		})
	}
}

func TestPermessageDeflateBinaryFrameKeepsUnsupportedDataClose(t *testing.T) {
	// With the extension, RSV1 is valid on a binary frame (RFC 7692 section 6),
	// so the frame gets the same 1003 as any other binary frame.
	p := newWSTestPeer(t)
	p.ws.deflate = true
	p.send(wsTestClientFrame(true, 0x2|0x40, deflateTestMessage(t, []byte{1, 2, 3})))

	_, err := p.readText(t)
	if err == nil || !strings.Contains(err.Error(), "binary") {
		t.Fatalf("ReadText() error = %v, want binary opcode error", err)
	}
	f := p.nextFrame(t)
	if f.opcode != 0x8 || !bytes.Equal(f.payload, []byte{0x03, 0xEB}) {
		t.Fatalf("server frame = %+v, want close 1003", f)
	}
}

func TestPermessageDeflateDecompressionBomb(t *testing.T) {
	p := newWSTestPeer(t)
	p.ws.deflate = true
	p.ws.SetLimits(4096, 0, 0)
	bomb := deflateTestMessage(t, make([]byte, 1<<20)) // 1 MiB of zeros, ~1 KiB on the wire
	if len(bomb) > 4096 {
		t.Fatalf("test bomb is %d bytes on the wire, want it under the limit", len(bomb))
	}
	p.send(wsTestClientFrame(true, 0x1|0x40, bomb))

	_, err := p.readText(t)
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("ReadText() error = %v, want too large error", err)
	}
	f := p.nextFrame(t)
	if f.opcode != 0x8 || !bytes.Equal(f.payload, []byte{0x03, 0xF1}) {
		t.Fatalf("server frame = %+v, want close 1009", f)
	}
}

func TestPermessageDeflateMessageAtLimit(t *testing.T) {
	p := newWSTestPeer(t)
	p.ws.deflate = true
	p.ws.SetLimits(4096, 0, 0)
	in := bytes.Repeat([]byte("a"), 4096)
	p.send(wsTestClientFrame(true, 0x1|0x40, deflateTestMessage(t, in)))
	got, err := p.readText(t)
	if err != nil || !bytes.Equal(got, in) {
		t.Fatalf("ReadText() = %d bytes, %v; want exactly the %d byte limit", len(got), err, len(in))
	}
}

func TestPermessageDeflateInvalidFramesCloseWithProtocolError(t *testing.T) {
	compressed := deflateTestMessage(t, []byte("hello hello hello"))
	tests := []struct {
		name    string
		deflate bool
		frames  [][]byte
		wantErr string
	}{
		{name: "RSV1 without negotiation", deflate: false, frames: [][]byte{wsTestClientFrame(true, 0x1|0x40, compressed)}, wantErr: "RSV"},
		{name: "RSV2 with deflate", deflate: true, frames: [][]byte{wsTestClientFrame(true, 0x1|0x20, []byte("hi"))}, wantErr: "RSV"},
		{name: "RSV3 with deflate", deflate: true, frames: [][]byte{wsTestClientFrame(true, 0x1|0x10, []byte("hi"))}, wantErr: "RSV"},
		{name: "RSV1 on control frame", deflate: true, frames: [][]byte{wsTestClientFrame(true, 0x9|0x40, nil)}, wantErr: "RSV"},
		{name: "RSV1 on continuation frame", deflate: true, frames: [][]byte{
			wsTestClientFrame(false, 0x1|0x40, compressed[:2]),
			wsTestClientFrame(true, 0x0|0x40, compressed[2:]),
		}, wantErr: "RSV"},
		{name: "RSV1 on binary frame without negotiation", deflate: false, frames: [][]byte{wsTestClientFrame(true, 0x2|0x40, []byte{1, 2, 3})}, wantErr: "RSV"},
		{name: "corrupt compressed data", deflate: true, frames: [][]byte{wsTestClientFrame(true, 0x1|0x40, []byte{0xff, 0xff, 0xff, 0xff})}, wantErr: "inflate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newWSTestPeer(t)
			p.ws.deflate = tt.deflate
			p.send(tt.frames...)

			_, err := p.readText(t)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ReadText() error = %v, want error mentioning %q", err, tt.wantErr)
			}
			f := p.nextFrame(t)
			if f.opcode != 0x8 || !bytes.Equal(f.payload, []byte{0x03, 0xEA}) {
				t.Fatalf("server frame = %+v, want close 1002", f)
			}
		})
	}
}

func TestAppWSCompressionNegotiatesPermessageDeflate(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("WSCompression=%v", enabled), func(t *testing.T) {
			app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
				return &staticTextComp{html: "<p>hi</p>"}
			})
			app.WSCompression = enabled
			ts := httptest.NewServer(app)
			defer ts.Close()

			conn, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
			if err != nil {
				t.Fatalf("dial: %v", err)
			}
			defer conn.Close()
			fmt.Fprintf(conn, "GET /_gox/ws HTTP/1.1\r\nHost: localhost\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
				"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n"+
				"Sec-WebSocket-Extensions: permessage-deflate; client_max_window_bits\r\n\r\n")
			resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
			if err != nil {
				t.Fatalf("read handshake response: %v", err)
			}
			if resp.StatusCode != http.StatusSwitchingProtocols {
				t.Fatalf("status = %d, want 101", resp.StatusCode)
			}
			got := resp.Header.Get("Sec-WebSocket-Extensions")
			if enabled != strings.HasPrefix(got, "permessage-deflate") {
				t.Fatalf("Sec-WebSocket-Extensions = %q with WSCompression=%v", got, enabled)
			}
		})
	}
}

func TestCheckSameOriginRequiresMatchingScheme(t *testing.T) {
	reqHTTPS := httptest.NewRequest(http.MethodGet, "https://app.example.com/_gox/ws", nil)
	reqHTTPS.Host = "app.example.com"
	reqHTTPS.Header.Set("Origin", "http://app.example.com")
	if checkSameOrigin(reqHTTPS) {
		t.Fatal("checkSameOrigin accepted http:// Origin on https request")
	}

	reqHTTPS.Header.Set("Origin", "https://app.example.com")
	if !checkSameOrigin(reqHTTPS) {
		t.Fatal("checkSameOrigin rejected matching https:// Origin")
	}

	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &staticTextComp{html: "<p>hi</p>"}
	})
	app.TrustProxy = true

	proxied := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/_gox/ws", nil)
	proxied.Header.Set("X-Forwarded-Host", "app.example.com")
	proxied.Header.Set("X-Forwarded-Proto", "https")
	proxied.Header.Set("Origin", "http://app.example.com")
	if app.checkSameOrigin(proxied) {
		t.Fatal("App.checkSameOrigin accepted http:// Origin when X-Forwarded-Proto is https")
	}

	proxied.Header.Set("Origin", "https://app.example.com")
	if !app.checkSameOrigin(proxied) {
		t.Fatal("App.checkSameOrigin rejected matching https:// Origin behind trusted proxy")
	}

	// TLS-terminating proxy preserving Host without TrustProxy enabled (e.g. Render)
	untrustedTLSProxy := httptest.NewRequest(http.MethodGet, "http://app.example.com/_gox/ws", nil)
	untrustedTLSProxy.Host = "app.example.com"
	untrustedTLSProxy.Header.Set("Origin", "https://app.example.com")
	appNoProxy := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &staticTextComp{html: "<p>hi</p>"}
	})
	if !appNoProxy.checkSameOrigin(untrustedTLSProxy) {
		t.Fatal("App.checkSameOrigin rejected https:// same-host Origin behind TLS-terminating proxy")
	}
}
