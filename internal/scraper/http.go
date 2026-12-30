package scraper

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/html/charset"
	"golang.org/x/net/proxy"
	"golang.org/x/text/encoding"
)

const (
	maxStoreBody     = 4 << 20
	maxStoreHeaders  = 64 << 10
	storeHTTPTimeout = 6 * time.Second
	storeDialTimeout = 3 * time.Second
)

var storeChallenge = regexp.MustCompile(`(?i)<title[^>]*>\s*(just a moment|attention required|access denied|request blocked|robot check|verify you are human)\b|(?:id|action)\s*=\s*["'][^"']*(?:challenge-form|/errors/validatecaptcha|captchacharacters)|(?:window\.)?_cf_chl_opt\s*=`)

func (r *Router) fetchHTTP(ctx context.Context, req Request, proxyURL *url.URL, attempt int) (Page, error) {
	ctx, cancel := context.WithTimeout(ctx, storeHTTPTimeout)
	defer cancel()

	page := Page{Method: "http"}
	if proxyURL != nil {
		page.Method = "http-proxy"
	}
	// The transport must neither consult ambient proxy variables nor retry a pooled connection.
	transport := &http.Transport{
		DialContext: func(_ context.Context, network, addr string) (net.Conn, error) {
			// net/http can detach reusable dials from the request; this dial is not reusable.
			return r.dialStore(ctx, network, addr, proxyURL, attempt)
		},
		TLSClientConfig:        r.tlsConfig,
		TLSHandshakeTimeout:    storeDialTimeout,
		MaxResponseHeaderBytes: maxStoreHeaders,
		DisableKeepAlives:      true,
		DisableCompression:     true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= 6 {
				return &FetchError{Outcome: Failed}
			}
			if via[len(via)-1].URL.Scheme == "https" && next.URL.Scheme != "https" {
				return &FetchError{Outcome: Denied}
			}
			if _, err := parseStoreURL(next.URL.String(), req.Source); err != nil {
				return err
			}
			next.Header.Del("Referer")
			return nil
		},
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return page, &FetchError{Outcome: Denied}
	}
	httpReq.Header.Set("Accept-Encoding", "gzip")
	httpReq.Header.Set("Accept-Language", "tr")
	httpReq.Header.Set("User-Agent", "trbooksearch")
	resp, err := client.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return page, classifyStoreError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := storeAccessError(resp); err != nil {
		return page, err
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return page, &FetchError{Outcome: Failed}
	}

	html, err := readStoreHTML(resp)
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return page, classifyStoreError(err)
	}
	if storeChallenge.MatchString(html) {
		return page, &FetchError{Outcome: Denied}
	}
	if err := storeStatusError(resp.StatusCode); err != nil {
		return page, err
	}
	if strings.TrimSpace(html) == "" {
		return page, &FetchError{Outcome: Unverifiable}
	}
	page.HTML, page.FinalURL = html, resp.Request.URL.String()
	return page, nil
}

func readStoreHTML(resp *http.Response) (string, error) {
	if resp.ContentLength > maxStoreBody {
		return "", &FetchError{Outcome: Unverifiable}
	}
	wire := &io.LimitedReader{R: resp.Body, N: maxStoreBody + 1}
	var body io.Reader = wire
	switch strings.ToLower(resp.Header.Get("Content-Encoding")) {
	case "", "identity":
	case "gzip":
		gz, err := gzip.NewReader(wire)
		if err != nil {
			return "", err
		}
		defer func() { _ = gz.Close() }()
		body = gz
	default:
		return "", &FetchError{Outcome: Unverifiable}
	}
	buffered := bufio.NewReaderSize(body, 1024)
	preview, err := buffered.Peek(1024)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	enc, _, _ := charset.DetermineEncoding(preview, resp.Header.Get("Content-Type"))
	body = buffered
	if enc != encoding.Nop {
		body = enc.NewDecoder().Reader(body)
	}
	raw, err := io.ReadAll(io.LimitReader(body, maxStoreBody+1))
	if wire.N == 0 || len(raw) > maxStoreBody {
		return "", &FetchError{Outcome: Unverifiable}
	}
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func storeAccessError(resp *http.Response) error {
	if strings.EqualFold(strings.TrimSpace(resp.Header.Get("Cf-Mitigated")), "challenge") {
		return &FetchError{Outcome: Denied}
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusUnavailableForLegalReasons:
		return &FetchError{Outcome: Denied}
	case http.StatusProxyAuthRequired:
		return &FetchError{Outcome: MissingConfig}
	case http.StatusTooManyRequests:
		return &FetchError{Outcome: RateLimited}
	default:
		return nil
	}
}

func storeStatusError(status int) error {
	switch {
	case status >= 200 && status < 300:
		return nil
	case status == http.StatusRequestTimeout || status == http.StatusGatewayTimeout:
		return &FetchError{Outcome: Timeout, Retryable: true}
	case status >= 500 && status <= 599:
		return &FetchError{Outcome: Failed, Retryable: true}
	default:
		return &FetchError{Outcome: Failed}
	}
}

func classifyStoreError(err error) *FetchError {
	var fetchErr *FetchError
	if errors.As(err, &fetchErr) {
		return fetchErr
	}
	switch {
	case errors.Is(err, ErrBrowserMissing):
		return &FetchError{Outcome: MissingConfig, Err: ErrBrowserMissing}
	case errors.Is(err, context.Canceled):
		return &FetchError{Outcome: Timeout, Err: context.Canceled}
	case errors.Is(err, context.DeadlineExceeded):
		return &FetchError{Outcome: Timeout, Retryable: true, Err: context.DeadlineExceeded}
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return &FetchError{Outcome: Timeout, Retryable: true}
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		// A blocked or failed local resolution is a direct-route network failure;
		// the proxy or provider route resolves the destination itself.
		return &FetchError{Outcome: Failed, Retryable: true}
	}
	for _, transient := range []error{
		io.EOF, io.ErrUnexpectedEOF, syscall.ECONNREFUSED, syscall.ECONNRESET,
		syscall.ECONNABORTED, syscall.EHOSTUNREACH, syscall.ENETUNREACH, syscall.EPIPE,
	} {
		if errors.Is(err, transient) {
			return &FetchError{Outcome: Failed, Retryable: true}
		}
	}
	return &FetchError{Outcome: Failed}
}

func (r *Router) dialStore(
	ctx context.Context,
	network, addr string,
	proxyURL *url.URL,
	attempt int,
) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, storeDialTimeout)
	defer cancel()

	if proxyURL != nil {
		// The enforcing proxy resolves the allowlisted host; the local resolver never learns it.
		conn, err := r.dialStoreProxy(ctx, proxyURL, addr)
		if err != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return conn, err
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, &FetchError{Outcome: Denied}
	}

	// Direct sockets connect to the validated literal, never a second DNS lookup.
	// net/http still uses the original hostname for the HTTP Host and origin TLS checks.
	ips, err := r.storeIPs(ctx, host)
	if err != nil {
		return nil, err
	}
	ip := ips[attempt%len(ips)]
	destination := net.JoinHostPort(ip.Unmap().String(), port)
	conn, err := r.dial(ctx, network, destination)
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return conn, err
}

var errProxyAuth = errors.New("proxy kimlik doğrulaması reddedildi")

func (r *Router) dialStoreProxy(ctx context.Context, u *url.URL, target string) (net.Conn, error) {
	if u.Scheme == "socks5" {
		dialer, err := proxy.FromURL(u, storeProxyDial(r.dial))
		if err != nil {
			return nil, &FetchError{Outcome: MissingConfig}
		}
		conn, err := dialer.(proxy.ContextDialer).DialContext(ctx, "tcp", target)
		if err != nil {
			// x/net's protocol replies do not expose typed SOCKS status codes.
			msg := err.Error()
			switch {
			case strings.Contains(msg, "authentication failed"), strings.Contains(msg, "no acceptable authentication methods"):
				return nil, &FetchError{Outcome: MissingConfig, Err: errProxyAuth}
			case strings.Contains(msg, "connection not allowed by ruleset"):
				return nil, &FetchError{Outcome: Denied}
			case strings.Contains(msg, "unreachable"), strings.Contains(msg, "connection refused"):
				return nil, &FetchError{Outcome: Failed, Retryable: true}
			}
		}
		return conn, err
	}
	return r.openStoreTunnel(ctx, u, target)
}

type storeProxyDial func(context.Context, string, string) (net.Conn, error)

func (d storeProxyDial) Dial(network, addr string) (net.Conn, error) {
	return d(context.Background(), network, addr)
}

func (d storeProxyDial) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return d(ctx, network, addr)
}

func (r *Router) openStoreTunnel(ctx context.Context, u *url.URL, target string) (net.Conn, error) {
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	conn, err := r.dial(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return nil, err
	}
	tunnel, err := r.negotiateStoreTunnel(ctx, conn, u, target)
	if err != nil {
		_ = conn.Close()
	}
	return tunnel, err
}

func (r *Router) negotiateStoreTunnel(ctx context.Context, conn net.Conn, u *url.URL, target string) (net.Conn, error) {
	rawConn := conn
	stop := context.AfterFunc(ctx, func() { _ = rawConn.Close() })
	defer stop()
	if u.Scheme == "https" {
		cfg := &tls.Config{MinVersion: tls.VersionTLS12}
		if r.tlsConfig != nil {
			cfg = r.tlsConfig.Clone()
		}
		cfg.ServerName = u.Hostname()
		cfg.NextProtos = []string{"http/1.1"}
		secured := tls.Client(conn, cfg)
		if err := secured.HandshakeContext(ctx); err != nil {
			return nil, err
		}
		conn = secured
	}
	req := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Host: target},
		Host:   target,
		Header: make(http.Header),
	}
	if u.User != nil {
		password, _ := u.User.Password()
		req.SetBasicAuth(u.User.Username(), password)
		req.Header.Set("Proxy-Authorization", req.Header.Get("Authorization"))
		req.Header.Del("Authorization")
	}
	if err := req.Write(conn); err != nil {
		return nil, err
	}
	headers := &io.LimitedReader{R: conn, N: maxStoreHeaders}
	reader := bufio.NewReader(headers)
	resp, err := http.ReadResponse(reader, req)
	if headers.N == 0 {
		return nil, &FetchError{Outcome: Failed}
	}
	if err != nil {
		return nil, err
	}
	if err := storeAccessError(resp); err != nil {
		if resp.StatusCode == http.StatusProxyAuthRequired && classifyStoreError(err).Outcome == MissingConfig {
			return nil, &FetchError{Outcome: MissingConfig, Err: errProxyAuth}
		}
		return nil, err
	}
	if err := storeStatusError(resp.StatusCode); err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK || reader.Buffered() != 0 {
		return nil, &FetchError{Outcome: Failed}
	}
	return conn, nil
}

var nonpublicStoreNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

var globalStoreIPv6 = netip.MustParsePrefix("2000::/3")

func publicStoreIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Is6() && !globalStoreIPv6.Contains(ip) {
		return false
	}
	for _, blocked := range nonpublicStoreNetworks {
		if blocked.Contains(ip) {
			return false
		}
	}
	return true
}

func (r *Router) storeIPs(ctx context.Context, host string) ([]netip.Addr, error) {
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else {
		ips, err = r.lookupIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
	}
	for _, ip := range ips {
		if !publicStoreIP(ip) {
			return nil, &FetchError{Outcome: Denied}
		}
	}
	if len(ips) == 0 {
		return nil, &FetchError{Outcome: Failed}
	}
	return ips, nil
}
