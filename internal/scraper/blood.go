package scraper

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	bloodStartupLimit = 3 * time.Second
	bloodRenderLimit  = 20 * time.Second
	bloodOutputLimit  = 8 << 20
)

// ErrBrowserMissing identifies a missing local blood-browser executable.
var ErrBrowserMissing = errors.New("blood-browser kurulumu bulunamadı")

// Browser owns one lazy local Blood service and the lifetime of its render calls.
// The router limits concurrency across the local, isolated and cloud clients.
type Browser struct {
	mu       sync.Mutex
	closed   bool
	lifetime context.Context
	cancel   context.CancelFunc
	active   sync.WaitGroup
	local    *bloodLaunch
}

type bloodLaunch struct {
	cancel      context.CancelFunc
	ready, done chan struct{}
	waiters     int           // guarded by Browser.mu
	started     bool          // guarded by Browser.mu
	control     *bloodControl // published by ready
	err         error         // published by ready
	stopErr     error         // published by done
}

type bloodControl struct {
	client *http.Client
	base   string
	token  string
}

type bloodJob struct {
	URL       string   `json:"url"`
	Selector  string   `json:"wait_selector,omitempty"`
	Proxy     string   `json:"proxy,omitempty"`
	Block     []string `json:"block"`
	TimeoutMS int64    `json:"timeout_ms"`
	JSON      bool     `json:"json"`
}

type bloodResult struct {
	URL         string `json:"url"`
	Content     string `json:"content"`
	ContentType string `json:"content_type"`
	Status      int    `json:"status"`
}

// Render fetches an unnamed JavaScript-rendered page using the router's selected route.
func (b *Browser) Render(ctx context.Context, req Request) (Page, error) {
	if _, err := parseStoreURL(req.URL, req.Source); err != nil {
		return Page{}, bloodFailure(Denied, false, nil)
	}
	ctx, cancel := context.WithTimeout(ctx, bloodRenderLimit)
	defer cancel()
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return Page{}, bloodContextFailure(context.Canceled)
	}
	if b.lifetime == nil {
		b.lifetime, b.cancel = context.WithCancel(context.Background())
	}
	stop := context.AfterFunc(b.lifetime, cancel)
	b.active.Add(1)
	b.mu.Unlock()
	defer stop()
	defer b.active.Done()
	if err := ctx.Err(); err != nil {
		return Page{}, bloodContextFailure(err)
	}
	if req.proxyURL != "" {
		return renderIsolatedBlood(ctx, req)
	}
	control, err := b.localControl(ctx)
	if err != nil {
		return Page{}, err
	}
	return control.render(ctx, req, "blood")
}

// Close cancels outstanding renders and reaps the owned service without starting one.
func (b *Browser) Close() error {
	b.mu.Lock()
	b.closed = true
	if b.cancel != nil {
		b.cancel()
	}
	launch := b.local
	b.mu.Unlock()
	b.active.Wait()
	if launch != nil {
		<-launch.done
		return launch.stopErr
	}
	return nil
}

func (b *Browser) localControl(ctx context.Context) (*bloodControl, error) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, bloodContextFailure(context.Canceled)
	}
	launch := b.local
	if launch == nil {
		lifetime, cancel := context.WithCancel(b.lifetime)
		launch = &bloodLaunch{ready: make(chan struct{}), done: make(chan struct{}), cancel: cancel}
		b.local = launch
		go b.manageBlood(lifetime, launch)
	}
	launch.waiters++
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		launch.waiters--
		if launch.waiters == 0 && !launch.started {
			launch.cancel()
		}
		b.mu.Unlock()
	}()

	select {
	case <-ctx.Done():
		return nil, bloodContextFailure(ctx.Err())
	case <-launch.ready:
		return launch.control, launch.err
	}
}

func (b *Browser) manageBlood(ctx context.Context, launch *bloodLaunch) {
	defer func() {
		b.mu.Lock()
		close(launch.done)
		b.local = nil
		b.mu.Unlock()
	}()
	defer launch.cancel()

	control, child, err := startBlood(ctx)
	b.mu.Lock()
	launch.started = err == nil
	launch.control, launch.err = control, err
	close(launch.ready)
	b.mu.Unlock()
	if child == nil {
		return
	}
	defer control.client.CloseIdleConnections()
	select {
	case <-ctx.Done():
	case <-child.exited:
	}
	launch.stopErr = child.close()
}

type bloodChild struct {
	cmd    *exec.Cmd
	exited chan struct{}
	dir    string
}

func (b *bloodChild) close() error {
	err := stopBloodProcess(b.cmd.Process, b.exited)
	if os.RemoveAll(b.dir) != nil && err == nil {
		return errors.New("blood Browser geçici dizini temizlenemedi")
	}
	return err
}

func startBlood(ctx context.Context) (*bloodControl, *bloodChild, error) {
	cmd := exec.Command("blood-browser")
	if errors.Is(cmd.Err, exec.ErrNotFound) {
		return nil, nil, bloodFailure(MissingConfig, false, ErrBrowserMissing)
	}
	if !configureBloodProcess(cmd) {
		return nil, nil, bloodFailure(MissingConfig, false, errors.New("yerel Blood Browser hizmeti bu sistemde kullanılamıyor"))
	}
	if ctx.Err() != nil {
		return nil, nil, bloodContextFailure(ctx.Err())
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return nil, nil, bloodFailure(Failed, false, nil)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, nil, bloodFailure(Failed, false, nil)
	}
	addr := listener.Addr().String()
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close() // Blood accepts a port, not an inherited listener.

	dir, err := os.MkdirTemp("", "trbooksearch-blood-")
	if err != nil {
		return nil, nil, bloodFailure(Failed, false, nil)
	}
	token := hex.EncodeToString(secret[:])
	cmd.Args = append(cmd.Args, "serve", "--host", "127.0.0.1", "--port", strconv.Itoa(port),
		"--workers", "3", "--in-flight", "3", "--queue", "3", "--max-output", strconv.Itoa(bloodOutputLimit),
		"--timeout-ms", strconv.FormatInt(bloodRenderLimit.Milliseconds(), 10))
	cmd.Dir = dir
	cmd.Env = []string{"BLOOD_BROWSER_TOKEN=" + token, "HOME=" + dir, "XDG_CACHE_HOME=" + dir, "TMPDIR=" + dir}
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(dir)
		return nil, nil, bloodFailure(MissingConfig, false, errors.New("blood Browser başlatılamadı"))
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	child := &bloodChild{cmd: cmd, exited: exited, dir: dir}
	control := &bloodControl{client: bloodHTTPClient(), base: "http://" + addr, token: token}
	if err := control.waitReady(ctx, exited); err != nil {
		control.client.CloseIdleConnections()
		if stopErr := child.close(); stopErr != nil {
			return nil, nil, bloodFailure(classifyStoreError(err).Outcome, false, errors.Join(err, stopErr))
		}
		return nil, nil, err
	}
	return control, child, nil
}

func bloodHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext:            (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
			TLSHandshakeTimeout:    3 * time.Second,
			IdleConnTimeout:        5 * time.Second,
			MaxIdleConnsPerHost:    3,
			MaxResponseHeaderBytes: 32 << 10,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (c *bloodControl) waitReady(ctx context.Context, exited <-chan struct{}) error {
	ready, cancel := context.WithTimeout(ctx, bloodStartupLimit)
	defer cancel()
	ticker := time.NewTicker(30 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-exited:
			return bloodFailure(MissingConfig, false, errors.New("blood Browser hizmeti başlatılamadı"))
		case <-ready.Done():
			if err := ctx.Err(); err != nil {
				return bloodContextFailure(err)
			}
			return bloodFailure(MissingConfig, false, errors.New("blood Browser zamanında hazır olmadı"))
		case <-ticker.C:
			// The released port could be taken by another service. Only use a service that requires our token.
			probe, cancel := context.WithTimeout(ready, 250*time.Millisecond)
			unauth, err := c.readyProbe(probe, "")
			cancel()
			if err != nil {
				continue
			}
			if unauth != http.StatusUnauthorized {
				return bloodFailure(MissingConfig, false, errors.New("blood Browser yerel kimlik doğrulaması başarısız"))
			}
			probe, cancel = context.WithTimeout(ready, 250*time.Millisecond)
			status, err := c.readyProbe(probe, c.token)
			cancel()
			if err != nil || status == http.StatusServiceUnavailable {
				continue
			}
			if status != http.StatusOK {
				return bloodFailure(MissingConfig, false, errors.New("blood Browser yerel kimlik doğrulaması başarısız"))
			}
			return nil
		}
	}
}

func (c *bloodControl) readyProbe(ctx context.Context, token string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/ready", nil)
	if err != nil {
		return 0, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusOK {
		var body struct{ Ready *bool }
		if !decodeBloodJSON(resp.Body, &body, 4096) || body.Ready == nil {
			return http.StatusUnprocessableEntity, nil
		}
		if !*body.Ready {
			return http.StatusServiceUnavailable, nil
		}
	}
	return resp.StatusCode, nil
}

func (c *bloodControl) render(ctx context.Context, target Request, method string) (Page, error) {
	if err := ctx.Err(); err != nil {
		return Page{}, bloodContextFailure(err)
	}
	timeout := bloodRenderLimit
	if deadline, ok := ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(deadline))
	}
	job := bloodJob{
		URL: target.URL, Selector: target.WaitFor, Proxy: target.proxyURL,
		Block: []string{"image", "font", "media"}, TimeoutMS: max(1, timeout.Milliseconds()), JSON: true,
	}
	body, err := json.Marshal(job)
	if err != nil {
		return Page{}, bloodFailure(Failed, false, nil)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/html", bytes.NewReader(body))
	if err != nil {
		return Page{}, bloodFailure(MissingConfig, false, nil)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return Page{}, bloodContextFailure(ctx.Err())
		}
		if target.proxyURL != "" {
			return Page{}, isolatedBloodConnectionFailure(err)
		}
		return Page{}, bloodFailure(Failed, true, nil)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Page{}, bloodServiceFailure(resp)
	}
	var result bloodResult
	if !decodeBloodJSON(resp.Body, &result, bloodOutputLimit) {
		if ctx.Err() != nil {
			return Page{}, bloodContextFailure(ctx.Err())
		}
		return Page{}, bloodFailure(Unverifiable, false, nil)
	}
	if _, err := parseStoreURL(result.URL, target.Source); err != nil {
		return Page{}, bloodFailure(Denied, false, nil)
	}
	if storeChallenge.MatchString(result.Content) {
		return Page{}, bloodFailure(Denied, false, nil)
	}
	if result.Status < 200 || result.Status >= 300 {
		return Page{}, bloodDocumentFailure(result.Status)
	}
	media, _, _ := mime.ParseMediaType(result.ContentType)
	if (media != "text/html" && media != "application/xhtml+xml") || strings.TrimSpace(result.Content) == "" {
		return Page{}, bloodFailure(Unverifiable, false, nil)
	}
	return Page{HTML: result.Content, FinalURL: result.URL, Method: method}, nil
}

func decodeBloodJSON(r io.Reader, value any, limit int64) bool {
	bounded := &io.LimitedReader{R: r, N: limit + 1}
	decoder := json.NewDecoder(bounded)
	if decoder.Decode(value) != nil {
		return false
	}
	var trailing json.RawMessage
	return decoder.Decode(&trailing) == io.EOF && bounded.N > 0
}

func bloodFailure(outcome Outcome, retryable bool, err error) *FetchError {
	return &FetchError{Outcome: outcome, Retryable: retryable, Err: err}
}

func bloodContextFailure(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return bloodFailure(Timeout, true, err)
	}
	return err
}

func bloodServiceFailure(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return bloodFailure(MissingConfig, false, nil)
	case http.StatusForbidden:
		return bloodFailure(Denied, false, nil)
	case http.StatusUnprocessableEntity:
		return bloodFailure(LayoutChanged, false, nil)
	case http.StatusBadGateway:
		var failure struct{ Error struct{ Code string } }
		if decodeBloodJSON(resp.Body, &failure, 4096) {
			switch failure.Error.Code {
			case "dns_failed", "connect_failed":
				return bloodFailure(Failed, true, nil)
			case "tls_failed", "blocked", "too_many_redirects":
				return bloodFailure(Denied, false, nil)
			}
		}
		return bloodFailure(Failed, false, nil)
	default:
		return bloodDocumentFailure(resp.StatusCode)
	}
}

func bloodDocumentFailure(status int) error {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusProxyAuthRequired, http.StatusUnavailableForLegalReasons:
		return bloodFailure(Denied, false, nil)
	case http.StatusTooManyRequests:
		return bloodFailure(RateLimited, false, nil)
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return bloodFailure(Timeout, true, nil)
	case http.StatusInternalServerError, http.StatusServiceUnavailable:
		return bloodFailure(Failed, true, nil)
	default:
		return bloodFailure(Unverifiable, false, nil)
	}
}
