package bitwarden

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// TransportOptions configures how a client reaches its server beyond the
// address itself: extra request headers a reverse proxy in front of the
// server asks for (Cloudflare Access, an SSO gateway), and a private CA
// certificate for a server that signs with one. The zero value is the plain
// public-internet client.
type TransportOptions struct {
	// Headers are added to every request to the server's host: the API, the
	// identity endpoints, the config and the push socket. They are not sent
	// anywhere else, such as an attachment's signed storage URL on another
	// host.
	Headers map[string]string `json:"headers,omitempty"`
	// CACertPEM is one or more PEM certificates the server's certificate
	// chain is checked against instead of the system's roots.
	CACertPEM string `json:"caCertPem,omitempty"`
}

// IsZero reports whether o asks for nothing beyond the default client.
func (o TransportOptions) IsZero() bool {
	return len(o.Headers) == 0 && strings.TrimSpace(o.CACertPEM) == ""
}

// Validate checks the options before they are saved or used: every header
// name must be a valid token and its value one line, and the PEM must hold
// at least one certificate.
func (o TransportOptions) Validate() error {
	for name, value := range o.Headers {
		if !validHeaderName(name) {
			return fmt.Errorf("invalid header name %q", name)
		}
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("header %q has more than one line", name)
		}
	}
	if strings.TrimSpace(o.CACertPEM) != "" {
		if _, err := o.rootPool(); err != nil {
			return err
		}
	}
	return nil
}

func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for i := range len(name) {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c)):
		default:
			return false
		}
	}
	return true
}

// rootPool parses the custom CA certificates, or returns nil when none are
// set.
func (o TransportOptions) rootPool() (*x509.CertPool, error) {
	pem := strings.TrimSpace(o.CACertPEM)
	if pem == "" {
		return nil, nil
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(pem)) {
		return nil, errors.New("no certificate found in the CA certificate")
	}
	return pool, nil
}

// ParseHeaders reads the "Name: value" lines of the header editor. Blank
// lines and lines starting with # are skipped.
func ParseHeaders(text string) (map[string]string, error) {
	out := map[string]string{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			return nil, fmt.Errorf("line %d: expected \"Name: value\"", i+1)
		}
		name = strings.TrimSpace(name)
		value = strings.TrimSpace(value)
		if !validHeaderName(name) {
			return nil, fmt.Errorf("line %d: invalid header name %q", i+1, name)
		}
		if value == "" {
			return nil, fmt.Errorf("line %d: header %q has no value", i+1, name)
		}
		out[name] = value
	}
	return out, nil
}

// FormatHeaders writes headers as the "Name: value" lines ParseHeaders reads.
func FormatHeaders(headers map[string]string) string {
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	// Sorted so the editor shows the same text each time it opens.
	for i := 1; i < len(names); i++ {
		for j := i; j > 0 && names[j] < names[j-1]; j-- {
			names[j], names[j-1] = names[j-1], names[j]
		}
	}
	var b strings.Builder
	for _, name := range names {
		b.WriteString(name)
		b.WriteString(": ")
		b.WriteString(headers[name])
		b.WriteString("\n")
	}
	return b.String()
}

// httpClient builds the HTTP client for a server at base: the default
// transport, with the private CA when one is given, and the extra headers
// added to requests to that server's host only.
func (o TransportOptions) httpClient(base string, timeout time.Duration) (*http.Client, error) {
	extra, err := o.rootPool()
	if err != nil {
		return nil, err
	}
	def, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("unexpected default transport type")
	}
	tr := def.Clone()
	if extra != nil {
		// The system's roots stay trusted alongside the private CA, so
		// switching back to a public server keeps working.
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		pool.AppendCertsFromPEM([]byte(o.CACertPEM))
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	var rt http.RoundTripper = tr
	if len(o.Headers) > 0 {
		host := ""
		if u, err := url.Parse(base); err == nil {
			host = u.Host
		}
		rt = &headerTransport{base: tr, host: host, headers: o.Headers}
	}
	return &http.Client{Timeout: timeout, Transport: rt}, nil
}

// headerTransport adds the configured headers to every request to the
// server's host. Redirects and signed storage URLs on other hosts go
// without them, so a proxy token never leaves the server.
type headerTransport struct {
	base    http.RoundTripper
	host    string
	headers map[string]string
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.host != "" && strings.EqualFold(req.URL.Host, t.host) {
		clone := req.Clone(req.Context())
		clone.Header = req.Header.Clone()
		if clone.Header == nil {
			clone.Header = make(http.Header, len(t.headers))
		}
		for name, value := range t.headers {
			clone.Header.Set(name, value)
		}
		req = clone
	}
	return t.base.RoundTrip(req)
}
