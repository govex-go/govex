package server

import (
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/newoxanamerym/GoVex/pkg/flow"
	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

// sharedHandlerTestComp shows a shared flow next to private state that its "slow"
// handler changes while it holds the session worker.
type sharedHandlerTestComp struct {
	ctx     *goxrt.Context
	shared  *flow.Handle[int]
	private int
	entered chan struct{}
	release chan struct{}
}

func (c *sharedHandlerTestComp) Render(w io.Writer) error {
	c.shared.Sync()
	c.ctx.RegisterHandler("slow", func([]any) {
		c.private++
		close(c.entered)
		<-c.release
		c.private++
	})
	_, err := fmt.Fprintf(w, "<p>private:%d shared:%d</p>", c.private, c.shared.Data)
	return err
}

// Another goroutine writes a shared flow while a subscribed tab is still inside an
// event handler. The tab must render the result on its own session worker after the
// handler returns; go test -race reports any render or state access from the
// writer's goroutine.
func TestSharedFlowWriteDuringHandler(t *testing.T) {
	shared := flow.DefineShared("session-write-during-handler", 0)
	compCh := make(chan *sharedHandlerTestComp, 1)
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		c := &sharedHandlerTestComp{
			ctx:     ctx,
			shared:  shared.Use(ctx),
			entered: make(chan struct{}),
			release: make(chan struct{}),
		}
		compCh <- c
		return c
	})
	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	comp := <-compCh
	if msg := readTestWSMessage(t, br); !strings.Contains(msg.HTML, "private:0 shared:0") {
		t.Fatalf("unexpected initial HTML: %s", msg.HTML)
	}

	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "slow", Seq: 1})
	select {
	case <-comp.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("slow handler did not start")
	}

	const writes = 20
	writer := shared.Use(goxrt.NewContext())
	for i := 0; i < writes; i++ {
		writer.Ctrl.Mutate(func(n *int) { *n++ })
	}
	close(comp.release)

	want := fmt.Sprintf("private:2 shared:%d", writes)
	var html string
	for i := 0; i < 5 && !strings.Contains(html, want); i++ {
		html = readTestWSMessage(t, br).HTML
	}
	if !strings.Contains(html, want) {
		t.Fatalf("expected %q after the handler and the shared writes, got %s", want, html)
	}
}
