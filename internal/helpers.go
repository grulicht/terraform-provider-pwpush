package internal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// apiError is an answer with a status >= 300. Password Pusher reports errors
// as {"error": "..."}, validation errors as {"field": ["message", ...]}, and
// unknown paths (e.g. requests on the open-source edition) with an HTML page.
type apiError struct {
	Method     string
	Path       string
	StatusCode int
	Message    string
}

func newAPIError(method, path string, status int, body []byte) *apiError {
	e := &apiError{Method: method, Path: path, StatusCode: status}
	trimmed := bytes.TrimSpace(body)
	switch {
	case len(trimmed) == 0:
	case trimmed[0] == '{':
		var single struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		if json.Unmarshal(trimmed, &single) == nil && single.Error != "" {
			e.Message = single.Error
			if single.Message != "" {
				e.Message += ": " + single.Message
			}
			break
		}
		var fields map[string][]string
		if json.Unmarshal(trimmed, &fields) == nil && len(fields) > 0 {
			keys := make([]string, 0, len(fields))
			for k := range fields {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			parts := make([]string, 0, len(keys))
			for _, k := range keys {
				parts = append(parts, k+" "+strings.Join(fields[k], ", "))
			}
			e.Message = strings.Join(parts, "; ")
			break
		}
		e.Message = string(trimmed)
	case trimmed[0] == '<':
		e.Message = http.StatusText(status) + " (HTML page: the instance does not serve this API)"
	default:
		e.Message = string(trimmed)
	}
	return e
}

func (e *apiError) Error() string {
	msg := fmt.Sprintf("%s %s failed with status %d", e.Method, e.Path, e.StatusCode)
	if e.Message != "" {
		msg += ": " + e.Message
	}
	switch e.StatusCode {
	case http.StatusUnauthorized:
		msg += ". Check the API token (provider attribute token or PWPUSH_TOKEN); this API needs one."
	case http.StatusForbidden:
		msg += ". The object belongs to another user, or the action is disabled by policy."
	}
	return msg
}

func isAPINotFound(err error) bool {
	var ae *apiError
	return errors.As(err, &ae) && (ae.StatusCode == http.StatusNotFound || ae.StatusCode == http.StatusGone)
}

func statusOf(err error) int {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae.StatusCode
	}
	return 0
}

// doRequest sends an authenticated request to the API (path below /api/v2)
// and returns the body and headers of a 2xx answer, or an *apiError.
func doRequest(ctx context.Context, c *APIClient, method, p string, query url.Values, contentType string, body io.Reader, headers map[string]string) ([]byte, http.Header, error) {
	u := c.Endpoint + apiPrefix + p
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	if body == nil {
		body = http.NoBody
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("%s %s: %w", method, apiPrefix+p, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("%s %s: reading the answer: %w", method, apiPrefix+p, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, newAPIError(method, apiPrefix+p, resp.StatusCode, data)
	}
	return data, resp.Header, nil
}

// doJSON sends body (when not nil) as JSON and decodes the answer into out.
func doJSON(ctx context.Context, c *APIClient, method, p string, query url.Values, body, out any) error {
	var reader io.Reader
	contentType := ""
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader, contentType = bytes.NewReader(payload), "application/json"
	}
	data, _, err := doRequest(ctx, c, method, p, query, contentType, reader, nil)
	if err != nil {
		return err
	}
	return decodeJSON(method, p, data, out)
}

func decodeJSON(method, p string, data []byte, out any) error {
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s %s: parsing the answer: %w", method, apiPrefix+p, err)
	}
	return nil
}

// doMultipart sends fields and local files as multipart/form-data (how the
// API takes file attachments) and decodes the answer into out.
func doMultipart(ctx context.Context, c *APIClient, method, p string, fields map[string]string, fileField string, files []string, out any) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := w.WriteField(k, fields[k]); err != nil {
			return err
		}
	}
	for _, f := range files {
		if err := addFile(w, fileField, f); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	data, _, err := doRequest(ctx, c, method, p, nil, w.FormDataContentType(), bytes.NewReader(buf.Bytes()), nil)
	if err != nil {
		return err
	}
	return decodeJSON(method, p, data, out)
}

func addFile(w *multipart.Writer, field, path string) error {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return fmt.Errorf("opening file %s: %w", path, err)
	}
	defer f.Close()
	part, err := w.CreateFormFile(field, filepath.Base(path))
	if err != nil {
		return err
	}
	if _, err := io.Copy(part, f); err != nil {
		return fmt.Errorf("reading file %s: %w", path, err)
	}
	return nil
}

// maxPages is the most pages the API serves (page 1 to 200) and pageSize
// the items of a full page.
const (
	maxPages = 200
	pageSize = 50
)

// listPages reads a paginated list endpoint: page=1, 2, ... up to the
// X-Total-Pages header, or without the header up to the first page that is
// not full.
func listPages[T any](ctx context.Context, c *APIClient, p string, query url.Values) ([]T, error) {
	var all []T
	for page := 1; page <= maxPages; page++ {
		q := url.Values{}
		for k, v := range query {
			q[k] = v
		}
		q.Set("page", strconv.Itoa(page))
		data, header, err := doRequest(ctx, c, http.MethodGet, p, q, "", nil, nil)
		if err != nil {
			return nil, err
		}
		var items []T
		if err := decodeJSON(http.MethodGet, p, data, &items); err != nil {
			return nil, err
		}
		all = append(all, items...)
		if total, err := strconv.Atoi(header.Get("X-Total-Pages")); err == nil {
			if page >= total {
				return all, nil
			}
		} else if len(items) < pageSize {
			return all, nil
		}
		if len(items) == 0 {
			return all, nil
		}
	}
	return all, nil
}

// --- editions and features ---------------------------------------------------

// requireFeature adds an error and returns false when the instance does not
// offer a feature. what names the Terraform type.
func requireFeature(ctx context.Context, c *APIClient, what, feature string, diags *diag.Diagnostics) bool {
	if c == nil {
		return true
	}
	v, err := c.Version(ctx)
	if err != nil {
		diags.AddError("Unable to read the Password Pusher version", err.Error())
		return false
	}
	ok := true
	switch feature {
	case "requests":
		ok = v.Features.Requests.Enabled
	case "workspaces":
		ok = v.Features.Accounts.Enabled
	case "pro":
		ok = v.pro()
	}
	if ok {
		return true
	}
	diags.AddError(what+" is not available on this instance",
		fmt.Sprintf("%s needs %s, which this Password Pusher instance (%s edition %s) does not offer. It is available on pwpush.com "+
			"(us., eu., au.) and Password Pusher Pro.", what, featureNames[feature], v.Edition, v.ApplicationVersion))
	return false
}

var featureNames = map[string]string{
	"requests":   "requests (features.requests.enabled)",
	"workspaces": "workspaces (features.accounts.enabled)",
	"pro":        "the commercial edition",
}

// requireToken adds an error and returns false without an API token.
func requireToken(c *APIClient, what string, diags *diag.Diagnostics) bool {
	if c == nil || c.Token != "" {
		return true
	}
	diags.AddError(what+" needs an API token", "Set the provider attribute token (or PWPUSH_TOKEN) to an API token of your Password Pusher account.")
	return false
}

// pathEscape escapes one path segment.
func pathEscape(s string) string { return url.PathEscape(s) }
