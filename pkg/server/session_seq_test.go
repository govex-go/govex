package server

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

// These tests pin the seq/ack rules that client.js relies on when messages arrive
// out of order or when the page reconnects with a new session.

func TestOlderBindSeqIsIgnoredAndAckDoesNotGoBack(t *testing.T) {
	app := New("SeqOrder", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, label: "Init"}
	})
	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	init := readTestWSMessage(t, br)

	sendTestWSMessage(t, conn, clientMessage{Type: "bind", Seq: 2, Binds: map[string]string{"label": "Newer"}})
	if msg := readTestWSMessage(t, br); msg.Type != "patch" || msg.Ack != 2 || !strings.Contains(msg.HTML, "Newer:0") {
		t.Fatalf("expected patch ack=2 with Newer:0, got %+v", msg)
	}

	// A bind that the browser sent earlier but that arrives late must not overwrite the newer value.
	sendTestWSMessage(t, conn, clientMessage{Type: "bind", Seq: 1, Binds: map[string]string{"label": "Older"}})

	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "inc", Gen: init.Gen, Seq: 3})
	msg := readTestWSMessage(t, br)
	if msg.Type != "patch" || msg.Ack != 3 || !strings.Contains(msg.HTML, "Newer:1") {
		t.Fatalf("expected patch ack=3 with Newer:1 after the late bind, got %+v", msg)
	}
}

func TestAckNeverMovesBackwardsForOutOfOrderEvents(t *testing.T) {
	app := New("AckMonotonic", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, label: "L"}
	})
	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	init := readTestWSMessage(t, br)

	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "inc", Gen: init.Gen, Seq: 5})
	first := readTestWSMessage(t, br)
	if first.Ack != 5 || !strings.Contains(first.HTML, "L:1") {
		t.Fatalf("expected ack=5 with L:1, got %+v", first)
	}

	// client.js clears data-gox-pending for every seq <= ack, so the ack must not drop to 4.
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "inc", Gen: first.Gen, Seq: 4})
	second := readTestWSMessage(t, br)
	if second.Ack != 5 {
		t.Fatalf("expected ack to stay at 5 after an older seq, got %+v", second)
	}
}

func TestReconnectAcceptsClientSeqContinuingFromPreviousSession(t *testing.T) {
	app := New("ReconnectSeq", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, label: "L"}
	})
	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, br := dialTestWS(t, ts.URL)
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	init := readTestWSMessage(t, br)
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "inc", Gen: init.Gen, Seq: 50})
	if msg := readTestWSMessage(t, br); msg.Ack != 50 {
		t.Fatalf("expected ack=50 before the disconnect, got %+v", msg)
	}
	conn.Close()

	// client.js keeps counting from its last seq after a reconnect, while the server starts a new
	// session. The half-filled input comes back through "recover", and the next event is acked.
	conn2, br2 := dialTestWSPath(t, ts.URL, "/_gox/ws?recover=1")
	defer conn2.Close()
	_ = conn2.SetReadDeadline(time.Now().Add(5 * time.Second))
	sendTestWSMessage(t, conn2, clientMessage{Type: "recover", Binds: map[string]string{"label": "Draft"}})
	recovered := readTestWSMessage(t, br2)
	if recovered.Type != "patch" || !strings.Contains(recovered.HTML, "Draft:") {
		t.Fatalf("expected recovered Draft label, got %+v", recovered)
	}

	sendTestWSMessage(t, conn2, clientMessage{Type: "event", ID: "inc", Gen: recovered.Gen, Seq: 51, Binds: map[string]string{"label": "Draft"}})
	next := readTestWSMessage(t, br2)
	if next.Type != "patch" || next.Ack != 51 || !strings.Contains(next.HTML, "Draft:") {
		t.Fatalf("expected patch ack=51 keeping Draft after reconnect, got %+v", next)
	}
}
