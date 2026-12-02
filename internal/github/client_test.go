package github

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/gkzz/renodash/internal/testutil"
)

func TestSavedTokenCancelsRunningProcess(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	if err := listener.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	testutil.InstallFakeGH(t, "wait", listener.Addr().String())
	ctx, cancel := context.WithCancel(context.Background())
	var token string
	var fetchErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		token, fetchErr = githubToken(ctx)
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("fetch did not finish during cleanup")
		}
	}()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatalf("wait for helper startup: %v", err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	ready := make([]byte, len("ready\n"))
	if _, err := io.ReadFull(conn, ready); err != nil || string(ready) != "ready\n" {
		t.Fatalf("startup signal=%q err=%v", ready, err)
	}
	select {
	case <-done:
		t.Fatal("fetch returned before cancellation")
	default:
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("running helper was not canceled within the cleanup bound")
	}
	if token != "" || !errors.Is(fetchErr, context.Canceled) {
		t.Fatalf("token=%q err=%v; want empty token and context.Canceled", token, fetchErr)
	}
	// Returning a context error alone must not leave the helper alive.
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var extra [1]byte
	if n, err := conn.Read(extra[:]); n != 0 || err != io.EOF {
		t.Fatalf("helper connection remains open: n=%d err=%v", n, err)
	}
}
