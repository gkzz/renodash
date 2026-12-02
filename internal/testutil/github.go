package testutil

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// RouteGitHubServer routes the production client to a loopback TLS server.
func RouteGitHubServer(t *testing.T, server *httptest.Server) *http.Transport {
	t.Helper()
	// Route the Run entry point to the local TLS fixture.
	// Call only from tests that run serially.
	original := http.DefaultTransport
	transport := original.(*http.Transport).Clone()
	transport.Proxy = func(*http.Request) (*url.URL, error) {
		t.Error("GitHub request consulted the proxy")
		return nil, errors.New("unexpected proxy lookup")
	}
	transport.Protocols = new(http.Protocols)
	transport.Protocols.SetHTTP1(true)
	transport.Protocols.SetHTTP2(true)
	transport.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	transport.TLSClientConfig.ServerName = "example.com"
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "api.github.com:443" {
			t.Error("unexpected dial address")
			return nil, errors.New("unexpected dial address")
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = original })

	return transport
}
