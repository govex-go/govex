package server

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	wsGUID         = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	wsWriteTimeout = 10 * time.Second
	wsMaxFrameSize = 256 << 10
	// wsMaxFragments caps the frames (initial plus continuation) of one fragmented data message.
	wsMaxFragments = 1024

	// wsCloseGoingAway is RFC 6455 status code 1001 ("Going Away"), sent on server shutdown.
	wsCloseGoingAway = 1001
)

func parseWSOrigin(origin string) (*url.URL, bool) {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return nil, false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, false
	}
	return u, true
}

func sameOriginSchemeOK(originScheme, reqScheme string) bool {
	if strings.EqualFold(originScheme, reqScheme) {
		return true
	}
	// Behind a TLS-terminating reverse proxy without TrustProxy enabled, the
	// backend sees http while the browser sends an https Origin for the same host.
	// Never allow an http Origin when the request itself is https.
	return strings.EqualFold(reqScheme, "http") && strings.EqualFold(originScheme, "https")
}

func checkSameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, ok := parseWSOrigin(origin)
	if !ok {
		return false
	}
	reqScheme := "http"
	if r.TLS != nil || (r.URL != nil && strings.EqualFold(r.URL.Scheme, "https")) {
		reqScheme = "https"
	}
	return sameOriginSchemeOK(u.Scheme, reqScheme) && strings.EqualFold(u.Host, r.Host)
}

// checkSameOrigin is checkSameOrigin for an App: behind a trusted reverse
// proxy the public host and scheme arrive in X-Forwarded-Host / X-Forwarded-Proto,
// so the Origin is compared against the effective scheme and host.
func (a *App) checkSameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, ok := parseWSOrigin(origin)
	if !ok {
		return false
	}
	return sameOriginSchemeOK(u.Scheme, a.effectiveScheme(r)) && strings.EqualFold(u.Host, a.effectiveHost(r))
}

// originAllowed reports whether origin matches one of the configured allowlist
// entries. Both sides are compared as scheme + host, ignoring case and a
// trailing slash, so "https://Example.com/" matches "https://example.com".
func originAllowed(origin string, allowed []string) bool {
	u, ok := parseWSOrigin(origin)
	if !ok {
		return false
	}
	for _, raw := range allowed {
		candidate, ok := parseWSOrigin(strings.TrimRight(strings.TrimSpace(raw), "/"))
		if !ok {
			continue
		}
		if strings.EqualFold(u.Scheme, candidate.Scheme) && strings.EqualFold(u.Host, candidate.Host) {
			return true
		}
	}
	return false
}

// wsRateLimiter is a simple token bucket limiting messages per connection.
type wsRateLimiter struct {
	mu     sync.Mutex
	tokens float64
	last   time.Time
	rate   float64
	burst  float64
}

func newWSRateLimiter(eventsPerSecond, burst int) *wsRateLimiter {
	if eventsPerSecond <= 0 {
		return nil
	}
	if burst <= 0 {
		burst = eventsPerSecond
	}
	return &wsRateLimiter{
		tokens: float64(burst),
		last:   time.Now(),
		rate:   float64(eventsPerSecond),
		burst:  float64(burst),
	}
}

func (l *wsRateLimiter) allow() bool {
	return l.allowN(1)
}

func (l *wsRateLimiter) allowN(n int) bool {
	if l == nil || n <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.tokens += now.Sub(l.last).Seconds() * l.rate
	if l.tokens > l.burst {
		l.tokens = l.burst
	}
	l.last = now
	cost := float64(n)
	if l.tokens < cost {
		return false
	}
	l.tokens -= cost
	return true
}

// wsConn is a minimal, zero-dependency RFC 6455 WebSocket connection.
type wsConn struct {
	conn           net.Conn
	br             *bufio.Reader
	mu             sync.Mutex
	closeSent      bool
	readTimeout    time.Duration
	maxMessageSize int
	limiter        *wsRateLimiter
	deflate        bool // RFC 7692 permessage-deflate negotiated (see ws_deflate.go)
}

// SetLimits applies per-connection guards for incoming data messages.
// Values <= 0 leave the corresponding guard at its default / disabled state.
func (ws *wsConn) SetLimits(maxMessageBytes, eventsPerSecond, burst int) {
	if maxMessageBytes > 0 {
		ws.maxMessageSize = maxMessageBytes
	}
	if eventsPerSecond > 0 {
		ws.limiter = newWSRateLimiter(eventsPerSecond, burst)
	}
}

func headerContainsToken(h http.Header, key, token string) bool {
	for _, v := range h.Values(key) {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

func upgradeWebSocket(w http.ResponseWriter, r *http.Request) (*wsConn, error) {
	return upgradeWebSocketExt(w, r, false)
}

// upgradeWebSocketExt is upgradeWebSocket that also accepts permessage-deflate
// when allowDeflate is set and the client offers it.
func upgradeWebSocketExt(w http.ResponseWriter, r *http.Request, allowDeflate bool) (*wsConn, error) {
	if r.Method != http.MethodGet {
		return nil, errors.New("ws: method must be GET")
	}
	if !headerContainsToken(r.Header, "Upgrade", "websocket") {
		return nil, errors.New("ws: missing Upgrade: websocket header")
	}
	if !headerContainsToken(r.Header, "Connection", "upgrade") {
		return nil, errors.New("ws: missing Connection: Upgrade header")
	}
	if strings.TrimSpace(r.Header.Get("Sec-WebSocket-Version")) != "13" {
		w.Header().Set("Sec-WebSocket-Version", "13")
		return nil, errors.New("ws: unsupported Sec-WebSocket-Version (expected 13)")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		return nil, errors.New("ws: missing Sec-WebSocket-Key header")
	}
	decodedKey, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(decodedKey) != 16 {
		return nil, errors.New("ws: invalid Sec-WebSocket-Key header")
	}

	conn, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		if errors.Is(err, http.ErrNotSupported) {
			return nil, errors.New("ws: response writer does not support hijacking")
		}
		return nil, fmt.Errorf("ws: hijack: %w", err)
	}

	h := sha1.New()
	h.Write([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(h.Sum(nil))

	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n"
	deflate := false
	if allowDeflate {
		var ext string
		if ext, deflate = negotiateDeflate(r.Header); deflate {
			resp += "Sec-WebSocket-Extensions: " + ext + "\r\n"
		}
	}
	resp += "\r\n"

	if _, err := rw.WriteString(resp); err != nil {
		conn.Close()
		return nil, err
	}
	if err := rw.Flush(); err != nil {
		conn.Close()
		return nil, err
	}

	return &wsConn{
		conn:    conn,
		br:      rw.Reader,
		deflate: deflate,
	}, nil
}

func (ws *wsConn) closeProtocolError(msg string) error {
	_ = ws.writeFrame(0x8, []byte{0x03, 0xEA})
	return errors.New(msg)
}

func (ws *wsConn) closePolicyError(msg string) error {
	_ = ws.writeFrame(0x8, []byte{0x03, 0xF0}) // 1008 Policy Violation
	return errors.New(msg)
}

func (ws *wsConn) closeTooLargeError(msg string) error {
	_ = ws.writeFrame(0x8, []byte{0x03, 0xF1}) // 1009 Message Too Big
	return errors.New(msg)
}

// ReadText reads the next text message from the WebSocket client, handling ping/pong/close frames.
func (ws *wsConn) ReadText() ([]byte, error) {
	var full []byte
	var hdr [2]byte
	var ext2 [2]byte
	var ext8 [8]byte
	fragmented := false
	fragments := 0
	compressed := false
	maxMessageSize := wsMaxFrameSize
	if ws.maxMessageSize > 0 {
		maxMessageSize = ws.maxMessageSize
	}
	for {
		if ws.readTimeout > 0 {
			_ = ws.conn.SetReadDeadline(time.Now().Add(ws.readTimeout))
		}
		if _, err := io.ReadFull(ws.br, hdr[:]); err != nil {
			return nil, err
		}

		fin := hdr[0]&0x80 != 0
		rsv := hdr[0] & 0x70
		opcode := hdr[0] & 0x0F
		masked := hdr[1]&0x80 != 0
		payloadLen := uint64(hdr[1] & 0x7F)

		switch payloadLen {
		case 126:
			if _, err := io.ReadFull(ws.br, ext2[:]); err != nil {
				return nil, err
			}
			payloadLen = uint64(binary.BigEndian.Uint16(ext2[:]))
		case 127:
			if _, err := io.ReadFull(ws.br, ext8[:]); err != nil {
				return nil, err
			}
			payloadLen = binary.BigEndian.Uint64(ext8[:])
		}

		var maskKey [4]byte
		if masked {
			if _, err := io.ReadFull(ws.br, maskKey[:]); err != nil {
				return nil, err
			}
		}

		// RSV1 marks a compressed message: only with permessage-deflate, and
		// only on the first frame of a data message (RFC 7692 section 6).
		// Binary frames then get the same 1003 as uncompressed ones below.
		if rsv != 0 && (rsv != 0x40 || !ws.deflate || (opcode != 0x1 && opcode != 0x2)) {
			return nil, ws.closeProtocolError("ws: non-zero RSV bits")
		}

		switch opcode {
		case 0x0, 0x1, 0x8, 0x9, 0xA:
		case 0x2:
			_ = ws.writeFrame(0x8, []byte{0x03, 0xEB}) // 1003 Unsupported Data
			return nil, errors.New("ws: unsupported binary opcode")
		default:
			return nil, ws.closeProtocolError(fmt.Sprintf("ws: reserved opcode %#x", opcode))
		}

		if opcode >= 0x8 {
			if !fin {
				return nil, ws.closeProtocolError("ws: fragmented control frame")
			}
			if payloadLen > 125 {
				return nil, ws.closeProtocolError("ws: control frame too large")
			}
		}

		// Guard against oversized single or fragmented incoming data frames
		if payloadLen > uint64(maxMessageSize) || uint64(len(full))+payloadLen > uint64(maxMessageSize) {
			return nil, ws.closeTooLargeError("ws: frame too large")
		}

		// RFC 6455 section 5.1: client-to-server frames must be masked.
		if !masked {
			return nil, ws.closeProtocolError("ws: unmasked client frame")
		}

		// Rate limit every data, continuation, ping and pong frame; close frames stay exempt.
		if (opcode == 0x0 || opcode == 0x1 || opcode == 0x9 || opcode == 0xA) && !ws.limiter.allow() {
			return nil, ws.closePolicyError("ws: event rate limit exceeded")
		}

		if opcode == 0x0 && !fragmented {
			return nil, ws.closeProtocolError("ws: unexpected continuation frame")
		}
		if opcode == 0x1 && fragmented {
			return nil, ws.closeProtocolError("ws: unexpected text frame during fragmentation")
		}
		if opcode == 0x0 || opcode == 0x1 {
			fragments++
			if fragments > wsMaxFragments {
				return nil, ws.closePolicyError("ws: too many fragments")
			}
		}

		payload := make([]byte, payloadLen)
		if _, err := io.ReadFull(ws.br, payload); err != nil {
			return nil, err
		}
		for i := range payload {
			payload[i] ^= maskKey[i%4]
		}

		switch opcode {
		case 0x8: // Close
			_ = ws.writeFrame(0x8, nil)
			return nil, io.EOF
		case 0x9: // Ping -> reply Pong
			_ = ws.writeFrame(0xA, payload)
			continue
		case 0xA: // Pong
			continue
		case 0x1, 0x0: // Text or continuation
			if opcode == 0x1 {
				compressed = rsv != 0
			}
			full = append(full, payload...)
			if fin {
				if compressed {
					return ws.inflate(full, maxMessageSize)
				}
				return full, nil
			}
			fragmented = true
		}
	}
}

// WriteText sends a text frame to the client.
func (ws *wsConn) WriteText(data []byte) error {
	if ws.deflate {
		if c, ok := deflateMessage(data); ok {
			return ws.writeFrame(0x1|0x40, c) // RSV1: compressed message
		}
	}
	return ws.writeFrame(0x1, data)
}

// WritePing sends a WebSocket Ping control frame for heartbeat liveness checks.
func (ws *wsConn) WritePing() error {
	return ws.writeFrame(0x9, nil)
}

// WriteClose sends a Close control frame carrying the given status code (RFC 6455 section 7.4).
func (ws *wsConn) WriteClose(code uint16) error {
	payload := make([]byte, 2)
	binary.BigEndian.PutUint16(payload, code)
	return ws.writeFrame(0x8, payload)
}

// SetReadDeadline sets the read deadline on the underlying network connection.
func (ws *wsConn) SetReadDeadline(t time.Time) error {
	return ws.conn.SetReadDeadline(t)
}

// SetReadTimeout sets an inactivity timeout refreshed on every received frame (including Ping/Pong).
func (ws *wsConn) SetReadTimeout(d time.Duration) {
	ws.readTimeout = d
}

func (ws *wsConn) writeFrame(opcode byte, payload []byte) error {
	ws.mu.Lock()
	defer ws.mu.Unlock()

	if opcode == 0x8 {
		ws.closeSent = true
	}
	_ = ws.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))

	var hdrBuf [10]byte
	hdrBuf[0] = 0x80 | opcode
	n := len(payload)
	hdrLen := 2
	switch {
	case n < 126:
		hdrBuf[1] = byte(n)
	case n < 65536:
		hdrBuf[1] = 126
		binary.BigEndian.PutUint16(hdrBuf[2:4], uint16(n))
		hdrLen = 4
	default:
		hdrBuf[1] = 127
		binary.BigEndian.PutUint64(hdrBuf[2:10], uint64(n))
		hdrLen = 10
	}

	if n == 0 {
		_, err := ws.conn.Write(hdrBuf[:hdrLen])
		return err
	}
	bufs := net.Buffers{hdrBuf[:hdrLen], payload}
	_, err := bufs.WriteTo(ws.conn)
	return err
}

// drainBeforeClose discards unread client data after a Close frame has been
// sent. Closing a socket that still has unread data queued makes the OS emit a
// TCP reset (notably on Windows), which can discard the Close frame before the
// peer reads it.
func (ws *wsConn) drainBeforeClose(timeout time.Duration) {
	ws.mu.Lock()
	sent := ws.closeSent
	ws.mu.Unlock()
	if !sent {
		return
	}
	_ = ws.conn.SetReadDeadline(time.Now().Add(timeout))
	var buf [512]byte
	for {
		if _, err := ws.br.Read(buf[:]); err != nil {
			return
		}
	}
}

func (ws *wsConn) Close() error {
	return ws.conn.Close()
}
