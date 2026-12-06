package osv

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	maxPages     = 16
	maxPageBytes = 4 << 20
	queryTimeout = 60 * time.Second
)

type client struct {
	endpoint string
	http     *http.Client
	timeout  time.Duration
}

type packageIdentity struct {
	Name      string `json:"name"`
	Ecosystem string `json:"ecosystem"`
}

type query struct {
	Package packageIdentity `json:"package"`
	Version string          `json:"version"`
}

type pageRequest struct {
	query
	Token string `json:"page_token,omitempty"`
}

type affectedPackage struct {
	Package packageIdentity `json:"package"`
}

type record struct {
	ID        string            `json:"id"`
	Aliases   []string          `json:"aliases"`
	Modified  *time.Time        `json:"modified"`
	Withdrawn *time.Time        `json:"withdrawn"`
	Affected  []affectedPackage `json:"affected"`
}

// OSV identifiers use ASCII letters, digits, colons, underscores, dots, and hyphens.
var advisoryID = regexp.MustCompile(`^[A-Za-z0-9:_.-]+$`)

func (c client) lookup(ctx context.Context, q query) ([]Advisory, string) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	request := pageRequest{query: q}
	advisories := make(map[string]Advisory)
	withdrawn := make(map[string]bool)
	seenTokens := make(map[string]bool)
	var limitation string
	for range maxPages {
		records, next, failure := c.page(ctx, request)
		for _, raw := range records {
			var item record
			if err := json.Unmarshal(raw, &item); err != nil ||
				!advisoryID.MatchString(item.ID) || item.ID == "." || item.ID == ".." {
				limitation = "invalid_response"
				continue
			}
			if item.Withdrawn != nil {
				withdrawn[item.ID] = true
				delete(advisories, item.ID)
				continue
			}
			if !slices.ContainsFunc(item.Affected, func(affected affectedPackage) bool {
				return affected.Package == q.Package
			}) {
				limitation = "invalid_response"
				continue
			}
			if !withdrawn[item.ID] {
				advisories[item.ID] = Advisory{
					ID: item.ID, URL: "https://osv.dev/vulnerability/" + url.PathEscape(item.ID),
					Aliases: item.Aliases, Modified: item.Modified,
				}
			}
		}
		if failure != "" {
			limitation = failure
			break
		}
		if next == "" {
			request.Token = ""
			break
		}
		if seenTokens[next] {
			limitation = "repeated_page_token"
			break
		}
		seenTokens[next] = true
		request.Token = next
	}
	if request.Token != "" && limitation == "" {
		limitation = "page_limit"
	}
	out := make([]Advisory, 0, len(advisories))
	for _, advisory := range advisories {
		out = append(out, advisory)
	}
	slices.SortFunc(out, func(a, b Advisory) int { return strings.Compare(a.ID, b.ID) })
	return out, limitation
}

func (c client) page(ctx context.Context, request pageRequest) ([]json.RawMessage, string, string) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if ctx.Err() != nil {
		return nil, "", requestFailure(ctx, "request_failed")
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, "", "invalid_request"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, "", "invalid_request"
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", requestFailure(ctx, "request_failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, "", "http_status"
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes+1))
	if err != nil || ctx.Err() != nil {
		return nil, "", requestFailure(ctx, "response_read_failed")
	}
	if len(body) > maxPageBytes {
		return nil, "", "response_too_large"
	}
	fields := pageFields(body)
	if fields == nil {
		return nil, "", "invalid_response"
	}
	vulns, hasVulns := fields["vulns"]
	token, hasToken := fields["next_page_token"]
	if len(fields) != 0 && !hasVulns && !hasToken {
		return nil, "", "invalid_response"
	}
	var records []json.RawMessage
	var next *string
	if hasVulns && (json.Unmarshal(vulns, &records) != nil || records == nil) {
		return nil, "", "invalid_response"
	}
	if hasToken {
		if json.Unmarshal(token, &next) != nil || next == nil {
			return records, "", "invalid_response"
		}
		return records, *next, ""
	}
	return records, "", ""
}

// pageFields rejects duplicate keys before decoding the results or page token.
func pageFields(body []byte) map[string]json.RawMessage {
	decoder := json.NewDecoder(bytes.NewReader(body))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			return nil
		}
		if _, duplicate := fields[name]; duplicate {
			return nil
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil
		}
		fields[name] = value
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return nil
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil
	}
	return fields
}

func requestFailure(ctx context.Context, fallback string) string {
	switch ctx.Err() {
	case context.Canceled:
		return "canceled"
	case context.DeadlineExceeded:
		return "timeout"
	default:
		return fallback
	}
}
