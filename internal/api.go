package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
)

// The objects of the Password Pusher API v2 and the calls the provider makes.

// apiPush is a push as /api/v2/pushes returns it. Which fields are present
// depends on the edition and the endpoint: expire_after_duration, expires_at
// and the notify_* fields only on commercial instances, payload and files
// only when the push is retrieved.
type apiPush struct {
	URLToken            string     `json:"url_token"`
	HTMLURL             string     `json:"html_url"`
	JSONURL             string     `json:"json_url"`
	Name                *string    `json:"name"`
	Note                *string    `json:"note"`
	Passphrase          *string    `json:"passphrase"`
	Expired             bool       `json:"expired"`
	Deleted             bool       `json:"deleted"`
	ExpiredOn           *string    `json:"expired_on"`
	ExpiresAt           *string    `json:"expires_at"`
	ExpireAfterDays     *int64     `json:"expire_after_days"`
	ExpireAfterDuration *int64     `json:"expire_after_duration"`
	ExpireAfterViews    *int64     `json:"expire_after_views"`
	ViewsRemaining      *int64     `json:"views_remaining"`
	DaysRemaining       *int64     `json:"days_remaining"`
	DeletableByViewer   *bool      `json:"deletable_by_viewer"`
	RetrievalStep       *bool      `json:"retrieval_step"`
	CreatedAt           string     `json:"created_at"`
	UpdatedAt           string     `json:"updated_at"`
	AccountID           flexString `json:"account_id"`
	NotifyEmailsTo      *string    `json:"notify_emails_to"`
	NotifyLocale        *string    `json:"notify_emails_to_locale"`
	NotifyRecipients    *bool      `json:"notify_recipients"`
	Payload             *string    `json:"payload"`
	Files               []apiFile  `json:"files"`
}

type apiFile struct {
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	URL         string `json:"url"`
}

// apiRequest is a request (Pro): a secret URL the recipient answers with a
// secret ("open" until answered, then "ready", "closed" at the end).
type apiRequest struct {
	URLToken                string     `json:"url_token"`
	HTMLURL                 string     `json:"html_url"`
	JSONURL                 string     `json:"json_url"`
	Name                    *string    `json:"name"`
	Note                    *string    `json:"note"`
	State                   string     `json:"state"`
	CloseAfterDuration      *int64     `json:"close_after_duration"`
	CloseAfterAt            *string    `json:"close_after_at"`
	DaysRemaining           *int64     `json:"days_remaining"`
	RetrievalStep           *bool      `json:"retrieval_step"`
	IncludeRequestor        *bool      `json:"include_requestor"`
	ResponseFileAttachments *bool      `json:"response_file_attachments"`
	CreatedAt               string     `json:"created_at"`
	UpdatedAt               string     `json:"updated_at"`
	AccountID               flexString `json:"account_id"`
	Request                 *string    `json:"request"`
	Response                *string    `json:"response"`
	Files                   []apiFile  `json:"files"`
}

type apiAuditLog struct {
	IP        string  `json:"ip"`
	UserAgent string  `json:"user_agent"`
	Referrer  *string `json:"referrer"`
	Kind      string  `json:"kind"`
	CreatedAt string  `json:"created_at"`
}

type apiWorkspace struct {
	ID        flexString `json:"id"`
	Name      string     `json:"name"`
	CreatedAt string     `json:"created_at"`
	UpdatedAt string     `json:"updated_at"`
}

// flexString decodes a JSON string or number (workspace IDs were numbers
// before they became prefixed strings) into a string.
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*f = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*f = flexString(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("workspace id: %w", err)
	}
	*f = flexString(n.String())
	return nil
}

// --- owned objects -------------------------------------------------------------

// ownedIndex caches the objects of the token's user that a list endpoint
// returns, so refreshing many resources reads every list once per run. The
// active list is read first; the (usually long) expired or closed list only
// when an object is not active.
type ownedIndex[T any] struct {
	mu      sync.Mutex
	active  map[string]T
	ended   map[string]T
	key     func(T) string
	actives []string
	endeds  []string
}

func (ix *ownedIndex[T]) reset() {
	ix.mu.Lock()
	ix.active, ix.ended = nil, nil
	ix.mu.Unlock()
}

func (ix *ownedIndex[T]) load(ctx context.Context, c *APIClient, paths []string) (map[string]T, error) {
	out := map[string]T{}
	for _, p := range paths {
		items, err := listPages[T](ctx, c, p, nil)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			out[ix.key(it)] = it
		}
	}
	return out, nil
}

// lookup returns the object and whether it has ended (expired or closed).
func (ix *ownedIndex[T]) lookup(ctx context.Context, c *APIClient, token string) (T, bool, bool, error) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	var zero T
	if ix.active == nil {
		m, err := ix.load(ctx, c, ix.actives)
		if err != nil {
			return zero, false, false, err
		}
		ix.active = m
	}
	if it, ok := ix.active[token]; ok {
		return it, false, true, nil
	}
	if ix.ended == nil {
		m, err := ix.load(ctx, c, ix.endeds)
		if err != nil {
			return zero, false, false, err
		}
		ix.ended = m
	}
	it, ok := ix.ended[token]
	return it, ok, ok, nil
}

func newPushIndex() *ownedIndex[apiPush] {
	return &ownedIndex[apiPush]{
		key:     func(p apiPush) string { return p.URLToken },
		actives: []string{"/pushes/active"},
		endeds:  []string{"/pushes/expired"},
	}
}

func newRequestIndex() *ownedIndex[apiRequest] {
	return &ownedIndex[apiRequest]{
		key:     func(r apiRequest) string { return r.URLToken },
		actives: []string{"/requests/active"},
		endeds:  []string{"/requests/closed"},
	}
}

// --- calls ---------------------------------------------------------------------

// pushPath is the path of one push.
func pushPath(token string, suffix ...string) string {
	p := "/pushes/" + pathEscape(token)
	for _, s := range suffix {
		p += "/" + s
	}
	return p
}

func requestPath(token string, suffix ...string) string {
	p := "/requests/" + pathEscape(token)
	for _, s := range suffix {
		p += "/" + s
	}
	return p
}

// retrieve reads a push or request with its secret (GET /pushes/:token or
// /requests/:token). It counts as a view and may expire the object.
func retrieve[T any](ctx context.Context, c *APIClient, p, passphrase string) (*T, error) {
	headers := map[string]string{}
	if passphrase != "" {
		headers["X-Passphrase"] = passphrase
	}
	data, _, err := doRequest(ctx, c, http.MethodGet, p, nil, "", nil, headers)
	if err != nil {
		return nil, err
	}
	var out T
	if err := decodeJSON(http.MethodGet, p, data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// previewURL returns the secret URL of a push or request without a view.
func previewURL(ctx context.Context, c *APIClient, p string) (string, error) {
	var out struct {
		URL string `json:"url"`
	}
	if err := doJSON(ctx, c, http.MethodGet, p, nil, nil, &out); err != nil {
		return "", err
	}
	return out.URL, nil
}

// auditLogs reads every page of an audit log ({"logs": [...]}).
func auditLogs(ctx context.Context, c *APIClient, p string) ([]apiAuditLog, error) {
	var all []apiAuditLog
	for page := 1; page <= maxPages; page++ {
		var out struct {
			Logs []apiAuditLog `json:"logs"`
		}
		if err := doJSON(ctx, c, http.MethodGet, p, values("page", strconv.Itoa(page)), nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Logs...)
		if len(out.Logs) < pageSize {
			break
		}
	}
	return all, nil
}
