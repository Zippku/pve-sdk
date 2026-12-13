package pve

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
)

// Config selects token, ticket, or anonymous access for login.
type Config struct {
	HTTPClient          *http.Client
	TokenID             string
	TokenSecret         string
	Ticket              string
	CSRFPreventionToken string
}

// Client is safe for concurrent use. Supply request deadlines through context.
type Client struct {
	base          string
	http          *http.Client
	authorization string
	ticket        string
	csrf          string
	username      string
}

// New accepts an HTTPS origin or a reverse proxy URL ending in /api2/json.
// The client never follows redirects or uses a shared cookie jar.
func New(baseURL string, cfg Config) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || strings.Contains(baseURL, "#") {
		return nil, errors.New("pve: expected an HTTPS base URL without credentials, query or fragment")
	}
	base := strings.TrimRight(u.String(), "/")
	if !strings.HasSuffix(base, "/api2/json") {
		base += "/api2/json"
	}
	hc := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if cfg.HTTPClient != nil {
		hc.Transport = cfg.HTTPClient.Transport
		hc.Timeout = cfg.HTTPClient.Timeout
	}
	c := &Client{base: base, http: hc, ticket: cfg.Ticket, csrf: cfg.CSRFPreventionToken}
	if cfg.TokenID != "" || cfg.TokenSecret != "" {
		if c.ticket != "" || c.csrf != "" {
			return nil, errors.New("pve: token and ticket credentials are mutually exclusive")
		}
		owner, name, _ := strings.Cut(cfg.TokenID, "!")
		user, realm, _ := strings.Cut(owner, "@")
		if user == "" || realm == "" || name == "" || strings.Contains(name, "!") || cfg.TokenSecret == "" || strings.ContainsAny(cfg.TokenID, "=\r\n\t ") || strings.ContainsAny(cfg.TokenSecret, "\r\n\t ") {
			return nil, errors.New("pve: expected token ID user@realm!name and token secret")
		}
		c.authorization = "PVEAPIToken=" + cfg.TokenID + "=" + cfg.TokenSecret
	}
	if c.ticket == "" && c.csrf != "" || strings.ContainsAny(c.csrf, "\r\n") {
		return nil, errors.New("pve: invalid ticket and CSRF token pair")
	}
	return c, nil
}

// Directory is an entry of the API root.
type Directory struct {
	Subdir string `json:"subdir"`
}

// Index lists the resource groups served by this cluster.
func (c *Client) Index(ctx context.Context) ([]Directory, error) {
	return request[[]Directory](ctx, c.root().child("/"), http.MethodGet, nil)
}

type route struct {
	client *Client
	path   string
	err    error
}

func (c *Client) root() route { return route{client: c} }

func (r route) ticketOnly() route {
	if r.err == nil && r.client != nil && r.client.authorization != "" {
		r.err = errors.New("pve: endpoint does not accept API tokens")
	}
	return r
}

func validPath(path string) bool {
	for part := range strings.SplitSeq(path, "/") {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "\\\x00\r\n") {
			return false
		}
	}
	return true
}

func (r route) child(path string, args ...string) route {
	if r.err != nil {
		return r
	}
	for _, value := range args {
		start := strings.IndexByte(path, '{')
		end := strings.IndexByte(path, '}')
		name := path[start+1 : end]
		// Only fragment-delimited resources accept slash-bearing identifiers.
		if !validPath(value) || strings.Contains(value, "/") && name != "volume" && name != "cidr" {
			r.err = fmt.Errorf("pve: invalid path parameter %s", name)
			return r
		}
		r.path += path[:start] + url.PathEscape(value)
		path = path[end+1:]
	}
	r.path += path
	return r
}

// Do sends an API-relative, escaped path and decodes data into dst, or discards it if nil.
func (c *Client) Do(ctx context.Context, method, path string, params url.Values, dst any) (Metadata, error) {
	if dst != nil {
		v := reflect.ValueOf(dst)
		if v.Kind() != reflect.Pointer || v.IsNil() {
			return Metadata{}, errors.New("pve: destination must be a non-nil pointer or nil")
		}
	}
	decoded, err := url.PathUnescape(path)
	if err != nil || !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#") || (decoded != "/" && !validPath(decoded[1:])) {
		return Metadata{}, errors.New("pve: expected an escaped API path starting with /")
	}
	return route{client: c, path: path}.do(ctx, method, params, dst)
}

func request[T any](ctx context.Context, r route, method string, params any) (T, error) {
	var result T
	_, err := r.do(ctx, method, params, &result)
	return result, err
}

func (r route) execute(ctx context.Context, method string, params any) error {
	_, err := r.do(ctx, method, params, nil)
	return err
}

func (r route) do(ctx context.Context, method string, params, dst any) (Metadata, error) {
	req, err := r.newRequest(ctx, method, params)
	if err != nil {
		return Metadata{}, err
	}
	return r.sendJSON(req, dst)
}

func (r route) newRequest(ctx context.Context, method string, params any) (*http.Request, error) {
	if r.err != nil {
		return nil, r.err
	}
	c := r.client
	if c == nil || c.http == nil {
		return nil, errors.New("pve: uninitialized resource")
	}
	values, err := encode(params)
	if err != nil {
		return nil, err
	}
	endpoint := c.base + r.path
	var body io.Reader
	var contentType string
	switch method {
	case http.MethodGet, http.MethodDelete:
		if len(values.Values) != 0 {
			endpoint += "?" + values.Encode()
		}
	case http.MethodPut, http.MethodPost:
		body, contentType, err = values.body()
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("pve: unsupported method %q", method)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("pve: build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	if c.authorization != "" {
		req.Header.Set("Authorization", c.authorization)
	}
	if c.ticket != "" {
		req.AddCookie(&http.Cookie{Name: "PVEAuthCookie", Value: url.QueryEscape(c.ticket)})
		if method != http.MethodGet {
			if c.csrf == "" {
				return nil, errors.New("pve: ticket writes require a CSRF prevention token")
			}
			req.Header.Set("CSRFPreventionToken", c.csrf)
		}
	}
	return req, nil
}

func (r route) send(req *http.Request) (*http.Response, error) {
	resp, err := r.client.http.Do(req)
	if err != nil {
		return nil, transportError(req.Method, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		return nil, responseError(resp)
	}
	return resp, nil
}

func transportError(method string, err error) error {
	// A URL can contain a console ticket or a one-time password.
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	return fmt.Errorf("pve: %s: %w", method, err)
}
