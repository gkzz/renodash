package osv

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testClient(transport transportFunc) client {
	return client{endpoint: endpoint, http: &http.Client{Transport: transport}, timeout: time.Second}
}

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func advisoryPage(name string) string {
	return fmt.Sprintf(`{"vulns":[{"id":"GO-TEST","aliases":["CVE-TEST"],"modified":"2026-01-01T00:00:00Z","affected":[{"package":{"name":%q,"ecosystem":"Go"}}]}]}`, name)
}

var testQuery = query{Package: packageIdentity{Name: "example.org/module", Ecosystem: "Go"}, Version: "v1.2.0"}

func TestLookupPages(t *testing.T) {
	match := advisoryPage(testQuery.Package.Name)
	first := strings.TrimSuffix(match, "}") + `,"next_page_token":"next"}`
	for _, tt := range []struct {
		name       string
		bodies     []string
		wantCount  int
		limitation string
	}{
		{"empty intermediate page", []string{first, `{"next_page_token":"last"}`, `{"vulns":[]}`}, 1, ""},
		{"subsequent page failure", []string{first, ""}, 1, "http_status"},
		{"failure without any match", []string{`{"next_page_token":"next"}`, ""}, 0, "http_status"},
		{"repeat token", []string{first, first}, 1, "repeated_page_token"},
		{"withdrawn record", []string{`{"vulns":[{"id":"GO-TEST","withdrawn":"2026-01-01T00:00:00Z"}]}`}, 0, ""},
		{"malformed sibling", []string{strings.Replace(match, "[{", "[null,{", 1)}, 1, "invalid_response"},
		{"invalid advisory ID", []string{strings.Replace(match, "GO-TEST", "invalid id", 1)}, 0, "invalid_response"},
		{"dot path advisory ID", []string{strings.Replace(match, "GO-TEST", "..", 1)}, 0, "invalid_response"},
		{"invalid ID alongside a match", []string{strings.Replace(match, "[{", `[{"id":"invalid id","affected":[{"package":{"name":"example.org/module","ecosystem":"Go"}}]},{`, 1)}, 1, "invalid_response"},
		{"different package", []string{advisoryPage("example.org/other")}, 0, "invalid_response"},
		{"bad JSON", []string{`{"vulns":`}, 0, "invalid_response"},
		{"unexpected envelope", []string{`{"error":"bad"}`}, 0, "invalid_response"},
		{"null envelope", []string{"null"}, 0, "invalid_response"},
		{"null token", []string{`{"next_page_token":null}`}, 0, "invalid_response"},
		{"duplicate token hides continuation", []string{`{"next_page_token":"next","next_page_token":"","vulns":[]}`}, 0, "invalid_response"},
		{"duplicate records after a match", []string{first, `{"vulns":[],"vulns":[]}`}, 1, "invalid_response"},
		{"match with invalid token", []string{strings.TrimSuffix(match, "}") + `,"next_page_token":null}`}, 1, "invalid_response"},
		{"oversized body", []string{strings.Repeat(" ", maxPageBytes+1)}, 0, "response_too_large"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			c := testClient(func(r *http.Request) (*http.Response, error) {
				var req pageRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Fatal(err)
				}
				if calls >= len(tt.bodies) || req.query != testQuery || req.Token != []string{"", "next", "last"}[calls] {
					t.Fatalf("unexpected page %d: %+v", calls, req)
				}
				body := tt.bodies[calls]
				calls++
				if body == "" {
					return response(503, ""), nil
				}
				return response(200, body), nil
			})
			got, limitation := c.lookup(context.Background(), testQuery)
			if calls != len(tt.bodies) || len(got) != tt.wantCount || limitation != tt.limitation {
				t.Fatalf("lookup = %v, %q (%d requests)", got, limitation, calls)
			}
		})
	}
}

func TestLookupBounds(t *testing.T) {
	calls := 0
	c := testClient(func(*http.Request) (*http.Response, error) {
		calls++
		return response(200, fmt.Sprintf(`{"next_page_token":"%d"}`, calls)), nil
	})
	if _, limitation := c.lookup(context.Background(), testQuery); limitation != "page_limit" || calls != maxPages {
		t.Fatalf("got %q after %d requests", limitation, calls)
	}

	c = testClient(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	c.timeout = time.Millisecond
	if _, limitation := c.lookup(context.Background(), testQuery); limitation != "timeout" {
		t.Fatalf("got %q, want timeout", limitation)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, limitation := c.lookup(ctx, testQuery); limitation != "canceled" {
		t.Fatalf("got %q, want canceled", limitation)
	}
}
