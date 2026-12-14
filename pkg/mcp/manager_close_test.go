package mcp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func newBlockingToolTestConnection(
	t *testing.T,
) (*ServerConnection, *scriptedTransport, chan struct{}, chan struct{}) {
	t.Helper()
	conn, transport, err := newScriptedServerConnection(
		"session-blocking",
		&sdkmcp.CallToolResult{
			Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "ok"}},
		},
		nil,
	)
	if err != nil {
		t.Fatalf("newScriptedServerConnection() error = %v", err)
	}
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	transport.toolCallStarted = started
	transport.toolCallRelease = release
	return conn, transport, started, release
}

func waitForCallStarted(t *testing.T, started <-chan struct{}) {
	t.Helper()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for tool call to start")
	}
}

func TestCloseWithContext_TimeoutAndRejectNewCalls(t *testing.T) {
	conn, _, started, release := newBlockingToolTestConnection(t)
	mgr := NewManager()
	mgr.servers["blocking"] = conn

	callDone := make(chan error, 1)
	go func() {
		_, err := mgr.CallTool(context.Background(), "blocking", "echo", nil)
		callDone <- err
	}()
	waitForCallStarted(t, started)

	closeCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := mgr.CloseWithContext(closeCtx)
	if !errors.Is(err, ErrCloseTimeout) {
		t.Fatalf("CloseWithContext() error = %v, want ErrCloseTimeout", err)
	}

	if _, err := mgr.CallTool(context.Background(), "blocking", "echo", nil); !errors.Is(err, ErrManagerClosed) {
		t.Fatalf("CallTool after close error = %v, want ErrManagerClosed", err)
	}

	close(release)
	select {
	case err := <-callDone:
		if err != nil {
			t.Fatalf("blocked CallTool error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked CallTool did not finish after release")
	}

	if err := mgr.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("idempotent Close() error = %v", err)
	}
}

func TestClose_DefaultTimeoutBoundsNoDeadlineCallTool(t *testing.T) {
	conn, _, started, release := newBlockingToolTestConnection(t)
	mgr := NewManager()
	mgr.closeWaitTimeout = 50 * time.Millisecond
	mgr.servers["blocking"] = conn

	callDone := make(chan error, 1)
	go func() {
		_, err := mgr.CallTool(context.Background(), "blocking", "echo", nil)
		callDone <- err
	}()
	waitForCallStarted(t, started)

	start := time.Now()
	err := mgr.Close()
	elapsed := time.Since(start)
	if !errors.Is(err, ErrCloseTimeout) {
		t.Fatalf("Close() error = %v, want ErrCloseTimeout", err)
	}
	if elapsed > time.Second {
		t.Fatalf("Close() took %s, want bounded close", elapsed)
	}

	close(release)
	select {
	case err := <-callDone:
		if err != nil {
			t.Fatalf("blocked CallTool error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked CallTool did not finish after release")
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("final Close() error = %v", err)
	}
}

func TestCallTool_ConcurrentCloseNoRace(t *testing.T) {
	for i := 0; i < 10; i++ {
		t.Run(fmt.Sprintf("iter-%d", i), func(t *testing.T) {
			conn, _, started, release := newBlockingToolTestConnection(t)
			mgr := NewManager()
			mgr.servers["blocking"] = conn

			callDone := make(chan error, 1)
			go func() {
				_, err := mgr.CallTool(context.Background(), "blocking", "echo", nil)
				callDone <- err
			}()
			waitForCallStarted(t, started)

			closeDone := make(chan error, 1)
			go func() {
				closeDone <- mgr.CloseWithContext(context.Background())
			}()

			// Race new calls against Close. Those admitted before closed are
			// released below; those after closed must be rejected.
			var concurrentWG sync.WaitGroup
			for j := 0; j < 4; j++ {
				concurrentWG.Add(1)
				go func() {
					defer concurrentWG.Done()
					_, err := mgr.CallTool(context.Background(), "blocking", "echo", nil)
					if err != nil && !errors.Is(err, ErrManagerClosed) {
						t.Errorf("concurrent CallTool error = %v, want nil or ErrManagerClosed", err)
					}
				}()
			}

			time.Sleep(5 * time.Millisecond)
			close(release)
			concurrentWG.Wait()
			select {
			case err := <-callDone:
				if err != nil {
					t.Fatalf("blocked CallTool error = %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("blocked CallTool did not finish")
			}
			select {
			case err := <-closeDone:
				if err != nil {
					t.Fatalf("CloseWithContext() error = %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("CloseWithContext did not finish")
			}
			if _, err := mgr.CallTool(context.Background(), "blocking", "echo", nil); !errors.Is(err, ErrManagerClosed) {
				t.Fatalf("post-close CallTool error = %v, want ErrManagerClosed", err)
			}
		})
	}
}
