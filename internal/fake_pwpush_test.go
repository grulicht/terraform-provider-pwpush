package internal

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakePWPush is an in-memory Password Pusher (API v2, plus the v1 endpoints
// v0.1.2 of the provider used) for the unit tests. It behaves like the
// open-source edition 2.20 or, with pro set, like pwpush.com: requests,
// workspaces, expire_after_duration and expires_at.
type fakePWPush struct {
	*httptest.Server
	t *testing.T

	mu        sync.Mutex
	pro       bool
	token     string
	anonymous bool
	pushes    map[string]*fakePush
	requests  map[string]*fakeRequest
	order     []string
	seq       int
	calls     []string
	// hook, when set, answers a request before the fake does (return true).
	hook func(w http.ResponseWriter, r *http.Request) bool
}

type fakePush struct {
	apiPush
	owner string
	kind  string
	views int64
	logs  []apiAuditLog
}

type fakeRequest struct {
	apiRequest
	owner string
	logs  []apiAuditLog
}

const fakeToken = "test-token"

func newFakePWPush(t *testing.T) *fakePWPush {
	t.Helper()
	f := &fakePWPush{t: t, token: fakeToken, anonymous: true, pushes: map[string]*fakePush{}, requests: map[string]*fakeRequest{}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakePWPush) setPro(pro bool) {
	f.mu.Lock()
	f.pro = pro
	f.mu.Unlock()
}

// called reports whether the fake received "METHOD /path".
func (f *fakePWPush) called(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == call {
			return true
		}
	}
	return false
}

func (f *fakePWPush) push(token string) *fakePush {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pushes[token]
}

// expire marks a push expired, as running out of views or time does.
func (f *fakePWPush) expire(token string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p := f.pushes[token]; p != nil {
		f.expireLocked(p)
	}
}

func (f *fakePWPush) expireLocked(p *fakePush) {
	p.Expired = true
	on := "2026-12-16T12:00:00.000Z"
	p.ExpiredOn = &on
	p.ExpiresAt = nil
	zero := int64(0)
	p.ViewsRemaining = &zero
	p.DaysRemaining = &zero
	p.Payload = nil
}

func (f *fakePWPush) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	hook := f.hook
	f.mu.Unlock()
	if strings.HasPrefix(r.URL.Path, "/api/v2/") {
		recordAPICall(r.Method, r.URL.Path)
	}
	if hook != nil && hook(w, r) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	user := ""
	if auth := r.Header.Get("Authorization"); auth != "" {
		if auth != "Bearer "+f.token {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "You need to sign in or sign up before continuing."})
			return
		}
		user = "owner"
	}
	if r.Header.Get("X-User-Token") == f.token {
		user = "owner" // API v1 (v0.1.2)
	}
	p := strings.TrimPrefix(r.URL.Path, "/api/v2")
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/p.json":
		f.createPushV1(w, r, user)
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/p/") && strings.HasSuffix(r.URL.Path, ".json"):
		f.expirePush(w, strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/p/"), ".json"), user)
	case !strings.HasPrefix(r.URL.Path, "/api/v2/"):
		http.NotFound(w, r)
	case r.Method == http.MethodGet && p == "/version":
		f.version(w)
	case r.Method == http.MethodPost && p == "/generate":
		f.generate(w, r)
	case strings.HasPrefix(p, "/pushes"):
		f.servePushes(w, r, strings.TrimPrefix(p, "/pushes"), user)
	case strings.HasPrefix(p, "/requests") || p == "/workspaces" || p == "/accounts":
		if !f.pro {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "<!DOCTYPE html><html><body>The page you were looking for doesn't exist.</body></html>")
			return
		}
		if user == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "You need to sign in or sign up before continuing."})
			return
		}
		if p == "/workspaces" || p == "/accounts" {
			writeJSON(w, http.StatusOK, []map[string]any{
				{"id": "acct_oxQdpMWVm", "name": "My Personal Workspace", "created_at": "2023-10-27T10:00:00.000Z", "updated_at": "2023-10-27T10:00:00.000Z"},
				{"id": "acct_k9Lm2nPqR", "name": "Acme Corporation", "created_at": "2023-10-20T08:00:00.000Z", "updated_at": "2023-10-20T08:00:00.000Z"},
			})
			return
		}
		f.serveRequests(w, r, strings.TrimPrefix(p, "/requests"))
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not-found"})
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (f *fakePWPush) version(w http.ResponseWriter) {
	edition := "oss"
	if f.pro {
		edition = "pro"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"application_version": "2.20.1", "api_version": "2.0", "edition": edition,
		"features": map[string]any{
			"anonymous_access": f.anonymous,
			"accounts":         map[string]any{"enabled": f.pro},
			"requests":         map[string]any{"enabled": f.pro, "email_auto_dispatch": f.pro},
			"pushes": map[string]any{
				"enabled":          true,
				"file_attachments": map[string]any{"enabled": true, "requires_authentication": true},
				"url_pushes":       map[string]any{"enabled": true, "requires_authentication": false},
				"qr_code_pushes":   map[string]any{"enabled": true, "requires_authentication": false},
			},
			"password_generator": map[string]any{"enabled": true, "languages": []string{"en"}},
		},
	})
}

func (f *fakePWPush) generate(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	_ = json.NewDecoder(r.Body).Decode(&in)
	count := 1
	if c, ok := in["count"].(float64); ok {
		count = int(c)
	}
	if count < 1 || count > 10 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "count must be between 1 and 10"})
		return
	}
	typ, _ := in["type"].(string)
	if typ == "" {
		typ = "password"
	}
	results := make([]string, count)
	for i := range results {
		results[i] = fmt.Sprintf("generated-%s-%d", typ, i+1)
	}
	writeJSON(w, http.StatusOK, map[string]any{"type": typ, "entropy_bits": 77.5, "results": results})
}

// --- pushes ----------------------------------------------------------------------

// formFields reads the fields of a JSON body ({"push": {...}, ...}) or of a
// multipart form (push[field]) into a flat map, plus the file names.
func formFields(r *http.Request, wrapper string) (map[string]string, []string, error) {
	fields := map[string]string{}
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if ct == "multipart/form-data" {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			return nil, nil, err
		}
		for k, v := range r.MultipartForm.Value {
			name := k
			if strings.HasPrefix(k, wrapper+"[") {
				name = strings.TrimSuffix(strings.TrimPrefix(k, wrapper+"["), "]")
			}
			fields[name] = v[0]
		}
		var files []string
		for _, fh := range r.MultipartForm.File[wrapper+"[files][]"] {
			files = append(files, fh.Filename)
		}
		return fields, files, nil
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, nil, err
	}
	inner, _ := body[wrapper].(map[string]any)
	for k, v := range inner {
		fields[k] = fmt.Sprint(v)
	}
	for k, v := range body {
		if k != wrapper {
			fields[k] = fmt.Sprint(v)
		}
	}
	return fields, nil, nil
}

func (f *fakePWPush) createPushV1(w http.ResponseWriter, r *http.Request, user string) {
	fields, files, err := formFields(r, "password")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	p := f.newPush(fields, files, user)
	writeJSON(w, http.StatusCreated, p.apiPush)
}

func (f *fakePWPush) newPush(fields map[string]string, files []string, user string) *fakePush {
	f.seq++
	token := fmt.Sprintf("tok%04d", f.seq)
	base := f.URL
	p := &fakePush{owner: user, kind: fields["kind"]}
	p.URLToken = token
	p.HTMLURL = base + "/p/" + token
	p.JSONURL = base + "/p/" + token + ".json"
	if v := fields["name"]; v != "" {
		p.Name = &v
	}
	if v := fields["note"]; v != "" {
		p.Note = &v
	}
	if v := fields["passphrase"]; v != "" {
		p.Passphrase = &v
	}
	payload := fields["payload"]
	p.Payload = &payload
	days, views := int64(7), int64(5)
	if n, err := strconv.ParseInt(fields["expire_after_days"], 10, 64); err == nil {
		days = n
	}
	if n, err := strconv.ParseInt(fields["expire_after_views"], 10, 64); err == nil && n >= 1 && n <= 100 {
		views = n
	}
	p.ExpireAfterDays, p.ExpireAfterViews = &days, &views
	remainingViews, remainingDays := views, days
	p.ViewsRemaining, p.DaysRemaining = &remainingViews, &remainingDays
	deletable, retrieval := true, true
	if b, err := strconv.ParseBool(fields["deletable_by_viewer"]); err == nil {
		deletable = b
	}
	if b, err := strconv.ParseBool(fields["retrieval_step"]); err == nil {
		retrieval = b
	}
	p.DeletableByViewer, p.RetrievalStep = &deletable, &retrieval
	if retrieval {
		p.HTMLURL += "/r"
	}
	if f.pro {
		duration := int64(6)
		if n, err := strconv.ParseInt(fields["expire_after_duration"], 10, 64); err == nil {
			duration = n
		}
		p.ExpireAfterDuration = &duration
		at := "2026-12-17T12:00:00.000Z"
		p.ExpiresAt = &at
		if v := fields["notify_emails_to"]; v != "" {
			p.NotifyEmailsTo = &v
		}
		if ws := fields["workspace_id"]; ws != "" {
			p.AccountID = flexString(ws)
		} else if ws := fields["account_id"]; ws != "" {
			p.AccountID = flexString(ws)
		} else {
			p.AccountID = "acct_oxQdpMWVm"
		}
	}
	for _, name := range files {
		p.Files = append(p.Files, apiFile{Filename: name, ContentType: "application/octet-stream", URL: base + "/files/" + name})
	}
	p.CreatedAt = "2026-12-16T10:00:00.000Z"
	p.UpdatedAt = p.CreatedAt
	p.logs = []apiAuditLog{{IP: "127.0.0.1", UserAgent: "terraform", Kind: "creation", CreatedAt: p.CreatedAt}}
	f.pushes[token] = p
	f.order = append(f.order, token)
	return p
}

// summary is a push as create and the lists return it (no payload or files).
func (p *fakePush) summary() apiPush {
	s := p.apiPush
	s.Payload, s.Files = nil, nil
	return s
}

func (f *fakePWPush) servePushes(w http.ResponseWriter, r *http.Request, rest, user string) {
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	switch {
	case r.Method == http.MethodPost && rest == "":
		fields, files, err := formFields(r, "push")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if (len(files) > 0 || fields["kind"] == "file") && user == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "You need to sign in or sign up before continuing."})
			return
		}
		if user == "" && !f.anonymous {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "You need to sign in or sign up before continuing."})
			return
		}
		if fields["payload"] == "" && len(files) == 0 {
			writeJSON(w, http.StatusUnprocessableEntity, map[string][]string{"payload": {"can't be blank"}})
			return
		}
		p := f.newPush(fields, files, user)
		writeJSON(w, http.StatusCreated, p.summary())
	case r.Method == http.MethodGet && (rest == "/active" || rest == "/expired"):
		if user == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "You need to sign in or sign up before continuing."})
			return
		}
		var items []apiPush
		for i := len(f.order) - 1; i >= 0; i-- {
			p := f.pushes[f.order[i]]
			if p != nil && p.owner == user && p.Expired == (rest == "/expired") {
				items = append(items, p.summary())
			}
		}
		page(w, r, items)
	case len(parts) == 1 && parts[0] != "":
		p := f.pushes[parts[0]]
		if p == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not-found"})
			return
		}
		switch r.Method {
		case http.MethodGet:
			if p.Passphrase != nil && !p.Expired && r.Header.Get("X-Passphrase") != *p.Passphrase {
				p.logs = append(p.logs, apiAuditLog{Kind: "failed_passphrase", CreatedAt: "2026-12-16T11:00:00.000Z"})
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "This push has a passphrase that was incorrect or not provided."})
				return
			}
			out := p.apiPush
			if !p.Expired && (user == "" || user != p.owner) { // the creator's views are not counted
				p.views++
				left := *p.ExpireAfterViews - p.views
				p.ViewsRemaining = &left
				p.logs = append(p.logs, apiAuditLog{IP: "127.0.0.1", UserAgent: "terraform", Kind: "view", CreatedAt: "2026-12-16T11:00:00.000Z"})
				out = p.apiPush
				if left <= 0 {
					f.expireLocked(p)
				}
			}
			out.Expired = p.Expired
			writeJSON(w, http.StatusOK, out)
		case http.MethodDelete:
			f.expirePush(w, parts[0], user)
		default:
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not-found"})
		}
	case len(parts) == 2 && r.Method == http.MethodGet && parts[1] == "preview":
		p := f.pushes[parts[0]]
		if p == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not-found"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"url": p.HTMLURL})
	case len(parts) == 2 && r.Method == http.MethodGet && parts[1] == "audit":
		p := f.pushes[parts[0]]
		if p == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not-found"})
			return
		}
		if user == "" || p.owner != user {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "That push doesn't belong to you."})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"logs": p.logs})
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not-found"})
	}
}

func (f *fakePWPush) expirePush(w http.ResponseWriter, token, user string) {
	p := f.pushes[token]
	if p == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not-found"})
		return
	}
	if (user == "" || p.owner != user) && !*p.DeletableByViewer {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "That push is not deletable by viewers and does not belong to you."})
		return
	}
	f.expireLocked(p)
	p.Deleted = true
	p.logs = append(p.logs, apiAuditLog{Kind: "expire", CreatedAt: time.Now().UTC().Format(time.RFC3339)})
	writeJSON(w, http.StatusOK, p.summary())
}

// page answers a list endpoint with 50 items per page and X-Total-Pages.
func page[T any](w http.ResponseWriter, r *http.Request, items []T) {
	n, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || n < 1 {
		n = 1
	}
	total := (len(items) + pageSize - 1) / pageSize
	if total == 0 {
		total = 1
	}
	start := (n - 1) * pageSize
	end := start + pageSize
	if start > len(items) {
		start = len(items)
	}
	if end > len(items) {
		end = len(items)
	}
	w.Header().Set("X-Total-Pages", strconv.Itoa(total))
	out := items[start:end]
	if out == nil {
		out = []T{}
	}
	writeJSON(w, http.StatusOK, out)
}

// --- requests (commercial) ----------------------------------------------------------

func (f *fakePWPush) serveRequests(w http.ResponseWriter, r *http.Request, rest string) {
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	switch {
	case r.Method == http.MethodPost && rest == "":
		fields, files, err := formFields(r, "request")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if fields["request"] == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string][]string{"request": {"can't be blank"}})
			return
		}
		f.seq++
		token := fmt.Sprintf("req%04d", f.seq)
		q := &fakeRequest{owner: "owner"}
		q.URLToken = token
		q.HTMLURL = f.URL + "/r/" + token
		q.JSONURL = q.HTMLURL + ".json"
		q.State = "open"
		text := fields["request"]
		q.Request = &text
		if v := fields["name"]; v != "" {
			q.Name = &v
		}
		duration := int64(8)
		if n, err := strconv.ParseInt(fields["close_after_duration"], 10, 64); err == nil {
			duration = n
		}
		q.CloseAfterDuration = &duration
		at := "2026-12-19T10:00:00.000Z"
		q.CloseAfterAt = &at
		days := int64(3)
		q.DaysRemaining = &days
		yes, no := true, false
		q.RetrievalStep, q.IncludeRequestor, q.ResponseFileAttachments = &yes, &no, &no
		if b, err := strconv.ParseBool(fields["include_requestor"]); err == nil {
			q.IncludeRequestor = &b
		}
		q.AccountID = "acct_oxQdpMWVm"
		if ws := fields["workspace_id"]; ws != "" {
			q.AccountID = flexString(ws)
		}
		for _, name := range files {
			q.Files = append(q.Files, apiFile{Filename: name, ContentType: "application/octet-stream", URL: f.URL + "/files/" + name})
		}
		q.CreatedAt = "2026-12-16T10:00:00.000Z"
		q.logs = []apiAuditLog{{Kind: "creation", CreatedAt: q.CreatedAt}}
		f.requests[token] = q
		f.order = append(f.order, token)
		writeJSON(w, http.StatusCreated, q.apiRequest)
	case r.Method == http.MethodGet && (rest == "/active" || rest == "/open" || rest == "/ready" || rest == "/closed"):
		var items []apiRequest
		for _, token := range f.order {
			q := f.requests[token]
			if q == nil {
				continue
			}
			match := q.State == strings.TrimPrefix(rest, "/") || (rest == "/active" && q.State != "closed")
			if match {
				s := q.apiRequest
				s.Request, s.Response, s.Files = nil, nil, nil
				items = append(items, s)
			}
		}
		page(w, r, items)
	case len(parts) >= 1 && f.requests[parts[0]] == nil:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not-found"})
	case len(parts) == 1 && r.Method == http.MethodGet:
		q := f.requests[parts[0]]
		q.logs = append(q.logs, apiAuditLog{Kind: "view", CreatedAt: "2026-12-16T11:00:00.000Z"})
		writeJSON(w, http.StatusOK, q.apiRequest)
	case len(parts) == 1 && r.Method == http.MethodDelete:
		q := f.requests[parts[0]]
		q.State = "closed"
		q.Request, q.Response = nil, nil
		writeJSON(w, http.StatusOK, q.apiRequest)
	case len(parts) == 2 && r.Method == http.MethodPatch && parts[1] == "respond":
		q := f.requests[parts[0]]
		if q.State != "open" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "This request is not open."})
			return
		}
		fields, _, err := formFields(r, "request")
		if err != nil || fields["response"] == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string][]string{"response": {"can't be blank"}})
			return
		}
		resp := fields["response"]
		q.Response, q.Request, q.State = &resp, nil, "ready"
		q.logs = append(q.logs, apiAuditLog{Kind: "response", CreatedAt: "2026-12-16T11:00:00.000Z"})
		writeJSON(w, http.StatusOK, q.apiRequest)
	case len(parts) == 2 && r.Method == http.MethodGet && parts[1] == "preview":
		writeJSON(w, http.StatusOK, map[string]string{"url": f.requests[parts[0]].HTMLURL})
	case len(parts) == 2 && r.Method == http.MethodGet && parts[1] == "audit":
		writeJSON(w, http.StatusOK, map[string]any{"logs": f.requests[parts[0]].logs})
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not-found"})
	}
}
