package scraper

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"
)

const (
	isolatedBloodURLEnv   = "TRBOOKSEARCH_BLOOD_ISOLATED_URL"
	isolatedBloodTokenEnv = "TRBOOKSEARCH_BLOOD_ISOLATED_TOKEN"
	isolatedBloodProofEnv = "TRBOOKSEARCH_BLOOD_ISOLATED_PROOF"
	isolatedBloodCAEnv    = "TRBOOKSEARCH_BLOOD_ISOLATED_CA_FILE"
	isolatedBloodProofTTL = 7 * 24 * time.Hour
)

var errIsolatedBloodUnproven = errors.New("yalıtılmış Blood Browser veya geçerli çıkış ağı doğrulaması yok")

// The control service cannot vouch for its own egress. This local receipt is issued
// only after an operator's independent observation of the deployed isolation setup.
type isolatedBloodProof struct {
	Version      int       `json:"version"`
	Endpoint     string    `json:"endpoint"`
	PeerSPKI     string    `json:"peer_spki_sha256"`
	ProxyBinding string    `json:"proxy_binding"`
	VerifiedAt   time.Time `json:"verified_at"`
}

func renderIsolatedBlood(ctx context.Context, req Request) (Page, error) {
	base, token := isolatedBloodConfig()
	proof, err := readIsolatedBloodProof(os.Getenv(isolatedBloodProofEnv))
	if base == "" || err != nil || !proof.valid(base, token, req.proxyURL, time.Now()) {
		return Page{}, bloodFailure(MissingConfig, false, errIsolatedBloodUnproven)
	}
	client, err := isolatedBloodHTTPClient(proof.PeerSPKI)
	if err != nil {
		return Page{}, bloodFailure(MissingConfig, false, errIsolatedBloodUnproven)
	}
	defer client.CloseIdleConnections()
	control := bloodControl{client: client, base: base, token: token}
	return control.render(ctx, req, "blood-proxy")
}

func isolatedBloodConfig() (base, token string) {
	base = bloodHTTPSOrigin(os.Getenv(isolatedBloodURLEnv))
	token = os.Getenv(isolatedBloodTokenEnv)
	if len(token) < 24 || len(token) > 1024 {
		return "", ""
	}
	for _, char := range token {
		if char < '!' || char > '~' {
			return "", ""
		}
	}
	return base, token
}

func isolatedBloodConnectionFailure(err error) error {
	var cert *tls.CertificateVerificationError
	if errors.Is(err, errIsolatedBloodUnproven) || errors.As(err, &cert) {
		return bloodFailure(Denied, false, errIsolatedBloodUnproven)
	}
	return bloodFailure(MissingConfig, false, errIsolatedBloodUnproven)
}

func bloodHTTPSOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return ""
	}
	if u.Opaque != "" || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || u.RawFragment != "" {
		return ""
	}
	if path := u.EscapedPath(); path != "" && path != "/" {
		return ""
	}
	return "https://" + u.Host
}

func (p isolatedBloodProof) valid(base, token, proxy string, now time.Time) bool {
	pin, err := hex.DecodeString(p.PeerSPKI)
	age := now.Sub(p.VerifiedAt)
	return p.Version == 1 && p.Endpoint == base && err == nil && len(pin) == sha256.Size &&
		age >= 0 && age <= isolatedBloodProofTTL && hmac.Equal([]byte(p.ProxyBinding), []byte(bloodProxyBinding(token, proxy)))
}

func readIsolatedBloodProof(path string) (isolatedBloodProof, error) {
	var proof isolatedBloodProof
	file, err := openBloodConfigFile(path)
	if err != nil {
		return proof, errIsolatedBloodUnproven
	}
	defer func() { _ = file.Close() }()
	if !decodeBloodJSON(file, &proof, 4096) {
		return isolatedBloodProof{}, errIsolatedBloodUnproven
	}
	return proof, nil
}

func bloodProxyBinding(token, proxy string) string {
	mac := hmac.New(sha256.New, []byte(token))
	_, _ = io.WriteString(mac, "trbooksearch/blood-isolation/v1\x00")
	_, _ = io.WriteString(mac, proxy)
	return hex.EncodeToString(mac.Sum(nil))
}

func bloodSPKIPin(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}

func isolatedBloodHTTPClient(pin string) (*http.Client, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	if path := os.Getenv(isolatedBloodCAEnv); path != "" {
		file, err := openBloodConfigFile(path)
		if err != nil {
			return nil, errIsolatedBloodUnproven
		}
		defer func() { _ = file.Close() }()
		const maxCA = 1 << 20
		pem, err := io.ReadAll(io.LimitReader(file, maxCA+1))
		config.RootCAs = x509.NewCertPool()
		if err != nil || len(pem) > maxCA || !config.RootCAs.AppendCertsFromPEM(pem) {
			return nil, errIsolatedBloodUnproven
		}
	}
	if pin != "" {
		config.VerifyConnection = func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 || bloodSPKIPin(state.PeerCertificates[0]) != pin {
				return errIsolatedBloodUnproven
			}
			return nil
		}
	}
	client := bloodHTTPClient()
	client.Transport.(*http.Transport).TLSClientConfig = config
	return client, nil
}

func openBloodConfigFile(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errIsolatedBloodUnproven
	}
	return os.Open(path)
}
