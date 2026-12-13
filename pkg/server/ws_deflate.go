package server

import (
	"bytes"
	"compress/flate"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// RFC 7692 permessage-deflate for wsConn. Both directions run without context
// takeover: every message is compressed and inflated on its own, so no
// compression state is kept per connection between messages.

// wsDeflateResponse is the extension the server accepts in its 101 response.
// When the accepted offer carries server_max_window_bits, the response also
// echoes it (RFC 7692 section 7.1.2.1).
const wsDeflateResponse = "permessage-deflate; server_no_context_takeover; client_no_context_takeover"

// wsDeflateTail completes a received message for compress/flate: the
// 0x00 0x00 0xff 0xff that senders strip (RFC 7692 section 7.2.2), followed
// by an empty final block so the reader ends with io.EOF.
var wsDeflateTail = []byte{0x00, 0x00, 0xff, 0xff, 0x01, 0x00, 0x00, 0xff, 0xff}

var (
	wsFlateWriters = sync.Pool{New: func() any {
		fw, _ := flate.NewWriter(nil, flate.BestSpeed)
		return fw
	}}
	wsFlateReaders = sync.Pool{New: func() any { return flate.NewReader(bytes.NewReader(nil)) }}
)

// negotiateDeflate returns the Sec-WebSocket-Extensions value for the first
// permessage-deflate offer the server can honour, or ok false if there is none.
func negotiateDeflate(h http.Header) (response string, ok bool) {
	for _, v := range h.Values("Sec-WebSocket-Extensions") {
		for _, offer := range strings.Split(v, ",") {
			if response, ok := acceptDeflateOffer(offer); ok {
				return response, true
			}
		}
	}
	return "", false
}

func acceptDeflateOffer(offer string) (response string, ok bool) {
	params := strings.Split(offer, ";")
	if !strings.EqualFold(strings.TrimSpace(params[0]), "permessage-deflate") {
		return "", false
	}
	response = wsDeflateResponse
	seen := make(map[string]bool, len(params))
	for _, p := range params[1:] {
		name, value, hasValue := strings.Cut(strings.TrimSpace(p), "=")
		name = strings.ToLower(strings.TrimSpace(name))
		value = strings.Trim(strings.TrimSpace(value), `"`)
		if seen[name] {
			return "", false // RFC 7692 section 7: duplicate parameters make the offer invalid
		}
		seen[name] = true
		switch name {
		case "server_no_context_takeover", "client_no_context_takeover":
			if hasValue {
				return "", false
			}
		case "server_max_window_bits":
			// compress/flate always uses a 32 KiB window, so only 15 can be
			// honoured, and accepting it means echoing it (section 7.1.2.1).
			if value != "15" {
				return "", false
			}
			response += "; server_max_window_bits=15"
		case "client_max_window_bits":
			// Inflating accepts any window size, so the response omits this
			// parameter, which section 7.1.2.2 allows.
			if hasValue && !validWindowBits(value) {
				return "", false
			}
		default:
			return "", false
		}
	}
	return response, true
}

func validWindowBits(v string) bool {
	n, err := strconv.Atoi(v)
	return err == nil && n >= 8 && n <= 15 && strconv.Itoa(n) == v
}

// deflateMessage compresses one message with a fresh DEFLATE context. ok is
// false when compressing would not make the message smaller; it is then sent
// uncompressed, which RFC 7692 allows per message.
func deflateMessage(data []byte) (out []byte, ok bool) {
	var buf bytes.Buffer
	fw := wsFlateWriters.Get().(*flate.Writer)
	fw.Reset(&buf)
	_, err := fw.Write(data)
	if err == nil {
		err = fw.Flush()
	}
	fw.Reset(io.Discard)
	wsFlateWriters.Put(fw)

	out = buf.Bytes()
	if err != nil || !bytes.HasSuffix(out, wsDeflateTail[:4]) {
		return nil, false
	}
	out = out[:len(out)-4]
	if len(out) >= len(data) {
		return nil, false
	}
	return out, true
}

// inflate decompresses a received message, failing the connection with 1009
// when it grows past limit (decompression bombs) and with 1002 when the data
// is not valid DEFLATE. An empty payload is an empty message.
func (ws *wsConn) inflate(payload []byte, limit int) ([]byte, error) {
	if len(payload) == 0 {
		return []byte{}, nil
	}
	fr := wsFlateReaders.Get().(io.ReadCloser)
	defer func() {
		_ = fr.(flate.Resetter).Reset(bytes.NewReader(nil), nil)
		wsFlateReaders.Put(fr)
	}()
	src := io.MultiReader(bytes.NewReader(payload), bytes.NewReader(wsDeflateTail))
	if err := fr.(flate.Resetter).Reset(src, nil); err != nil {
		return nil, ws.closeProtocolError("ws: inflate: " + err.Error())
	}
	out, err := io.ReadAll(io.LimitReader(fr, int64(limit)+1))
	if err != nil {
		return nil, ws.closeProtocolError("ws: inflate: " + err.Error())
	}
	if len(out) > limit {
		return nil, ws.closeTooLargeError("ws: message too large after inflate")
	}
	return out, nil
}
