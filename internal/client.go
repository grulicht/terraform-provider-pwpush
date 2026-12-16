package internal

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// APIClient is the Password Pusher API v2 client every resource, data
// source, action and ephemeral resource shares. It sends the API token as a
// Bearer token when one is configured (anonymous use is possible where the
// instance allows it) and retries transient failures (retryTransport).
type APIClient struct {
	// Endpoint is the base URL of the instance, without /api/v2.
	Endpoint   string
	Token      string
	HTTPClient *http.Client

	versionOnce sync.Once
	version     *instanceVersion
	versionErr  error

	pushes   *ownedIndex[apiPush]
	requests *ownedIndex[apiRequest]
}

// providerConfig is the provider block with the environment defaults applied.
type providerConfig struct {
	Endpoint       string
	Token          string
	SkipSSLVerify  bool
	CACertFile     string
	CustomHeaders  map[string]string
	MaxRetries     int
	RequestTimeout string
}

const apiPrefix = "/api/v2"

func newAPIClient(cfg providerConfig) (*APIClient, error) {
	tlsConfig := &tls.Config{
		InsecureSkipVerify: cfg.SkipSSLVerify, //nolint:gosec // opt-in for self-signed certificates
		MinVersion:         tls.VersionTLS12,
	}
	if cfg.CACertFile != "" {
		pem, err := os.ReadFile(cfg.CACertFile)
		if err != nil {
			return nil, fmt.Errorf("reading ca_cert_file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("ca_cert_file %s holds no PEM certificate", cfg.CACertFile)
		}
		tlsConfig.RootCAs = pool
	}
	var base http.RoundTripper = &http.Transport{
		Proxy:           http.ProxyFromEnvironment,
		TLSClientConfig: tlsConfig,
	}
	if len(cfg.CustomHeaders) > 0 {
		base = &headerTransport{next: base, headers: cfg.CustomHeaders}
	}
	var timeout time.Duration
	if cfg.RequestTimeout != "" {
		var err error
		if timeout, err = time.ParseDuration(cfg.RequestTimeout); err != nil {
			return nil, fmt.Errorf("invalid request_timeout %q: %w", cfg.RequestTimeout, err)
		}
	}
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	endpoint = strings.TrimSuffix(endpoint, apiPrefix)
	return &APIClient{
		Endpoint:   endpoint,
		Token:      cfg.Token,
		HTTPClient: &http.Client{Transport: &retryTransport{next: base, maxRetries: cfg.MaxRetries, timeout: timeout}},
		pushes:     newPushIndex(),
		requests:   newRequestIndex(),
	}, nil
}

// headerTransport adds the provider's custom_headers to every request.
type headerTransport struct {
	next    http.RoundTripper
	headers map[string]string
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	for k, v := range t.headers {
		req.Header.Set(k, v)
	}
	return t.next.RoundTrip(req)
}

// instanceVersion is the answer of GET /api/v2/version: the edition (oss or
// commercial, i.e. pwpush.com and Self-Hosted Pro) and the enabled features.
type instanceVersion struct {
	ApplicationVersion string `json:"application_version"`
	APIVersion         string `json:"api_version"`
	Edition            string `json:"edition"`
	Features           struct {
		AnonymousAccess bool `json:"anonymous_access"`
		Accounts        struct {
			Enabled bool `json:"enabled"`
		} `json:"accounts"`
		Pushes struct {
			Enabled           bool             `json:"enabled"`
			EmailAutoDispatch bool             `json:"email_auto_dispatch"`
			FileAttachments   feature          `json:"file_attachments"`
			URLPushes         feature          `json:"url_pushes"`
			QRCodePushes      feature          `json:"qr_code_pushes"`
			PasswordGenerator generatorFeature `json:"password_generator"`
		} `json:"pushes"`
		PasswordGenerator generatorFeature `json:"password_generator"`
		Requests          struct {
			Enabled           bool `json:"enabled"`
			EmailAutoDispatch bool `json:"email_auto_dispatch"`
		} `json:"requests"`
	} `json:"features"`
	Subscription *struct {
		WorkspaceID   string `json:"workspace_id"`
		WorkspaceName string `json:"workspace_name"`
		Subscribed    bool   `json:"subscribed"`
		PlanName      string `json:"plan_name"`
	} `json:"subscription"`
}

type feature struct {
	Enabled                bool `json:"enabled"`
	RequiresAuthentication bool `json:"requires_authentication"`
}

type generatorFeature struct {
	Enabled   bool     `json:"enabled"`
	Languages []string `json:"languages"`
}

// pro reports a commercial instance (pwpush.com or Self-Hosted Pro).
func (v *instanceVersion) pro() bool { return v.Edition != "" && v.Edition != "oss" }

// Version reads GET /api/v2/version once per provider configuration.
func (c *APIClient) Version(ctx context.Context) (*instanceVersion, error) {
	c.versionOnce.Do(func() {
		var v instanceVersion
		if err := doJSON(ctx, c, http.MethodGet, "/version", nil, nil, &v); err != nil {
			c.versionErr = fmt.Errorf("reading the Password Pusher version: %w", err)
			return
		}
		c.version = &v
	})
	return c.version, c.versionErr
}
