package command

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gkzz/renodash/internal/testutil"
)

func TestRunFetchesIssueOverHTTP1(t *testing.T) {
	t.Setenv("GH_TOKEN", "fixture-token")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "")

	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.ProtoMajor != 1 {
			t.Errorf("issue request negotiated %s", req.Proto)
		}
		if req.Method != http.MethodGet || req.Host != "api.github.com" || req.URL.Path != "/repos/Owner/Repo/issues/4" {
			t.Error("unexpected issue request")
		}
		if req.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("unexpected authorization header")
		}
		if req.UserAgent() != "renodash" || req.Header.Get("X-GitHub-Api-Version") != "2022-11-28" {
			t.Error("unexpected GitHub API headers")
		}
		if _, err := fmt.Fprint(w, `{"body":"## Open","number":4,"html_url":"https://github.com/Owner/Repo/issues/4","updated_at":"2026-11-03T12:42:39Z"}`); err != nil {
			t.Error(err)
		}
	}))
	server.EnableHTTP2 = true
	server.TLS = &tls.Config{NextProtos: []string{"h2", "http/1.1"}}
	server.StartTLS()
	t.Cleanup(server.Close)

	transport := testutil.RouteGitHubServer(t, server)

	var out, diagnostic bytes.Buffer
	code := Run([]string{"get", "Owner/Repo#4"}, strings.NewReader(""), &out, &diagnostic)
	if code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	var result getResult
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Source.Repository != "Owner/Repo" || result.Source.IssueNumber != 4 ||
		result.Source.IssueURL != "https://github.com/Owner/Repo/issues/4" || result.PullRequests != nil {
		t.Fatalf("unexpected result: %+v", result)
	}
	t.Run("reject untrusted certificate", func(t *testing.T) {
		untrusted := transport.Clone()
		untrusted.TLSClientConfig.RootCAs = x509.NewCertPool()
		http.DefaultTransport = untrusted
		t.Cleanup(func() { http.DefaultTransport = transport })
		var out, diagnostic bytes.Buffer
		code := Run([]string{"get", "Owner/Repo#4"}, nil, &out, &diagnostic)
		if code != 1 || out.Len() != 0 || diagnostic.String() != "error: fetch Owner/Repo#4: GitHub issue request failed\n" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
		}
	})
}

func TestRunSkipsIssueAuthentication(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"parse"}, 0},
		{[]string{"version"}, 0},
		{[]string{"--help"}, 0},
		{[]string{"get", "--help"}, 0},
		{[]string{"get", "invalid"}, 1},
	} {
		var diagnostic bytes.Buffer
		code := Run(tc.args, strings.NewReader("## Open"), io.Discard, &diagnostic)
		if code != tc.code || strings.Contains(diagnostic.String(), "authentication") {
			t.Fatalf("%v: code=%d stderr=%q", tc.args, code, diagnostic.String())
		}
	}
}
