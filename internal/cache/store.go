// Package cache stores public search evidence and source diagnostics locally.
package cache

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/relevance"
	"github.com/lynicis/trbooksearch/internal/scraper"
	_ "modernc.org/sqlite"
)

const metadataTTL = 30 * 24 * time.Hour

type Store struct {
	db *sql.DB
}

// Key describes the scope of a retrieval, not the buyer's pricing options.
type Key struct {
	Site           string
	Query          offer.Query
	City, District string
}

// Entry separates usable evidence from observations that require a failed
// refresh before the caller may display them as stale.
type Entry struct {
	Fresh   offer.Batch
	Expired []offer.Offer
}

// Check records the most recent diagnostic for a source.
type Check struct {
	Site, Method, Reason string
	Outcome              scraper.Outcome
	CheckedAt            time.Time
	SupportCheckedAt     time.Time
	Duration             time.Duration
}

// Open uses the private application cache directory if path is empty.
func Open(path string) (*Store, error) {
	if path == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return nil, fmt.Errorf("locate user cache: %w", err)
		}
		dir := filepath.Join(base, "trbooksearch")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create cache directory: %w", err)
		}
		path = filepath.Join(dir, "evidence.sqlite")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve cache path: %w", err)
	}
	if err := privateFile(path); err != nil {
		return nil, fmt.Errorf("secure cache file: %w", err)
	}
	uriPath := filepath.ToSlash(path)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath // SQLite uses /C:/... for Windows drive paths.
	}
	dsn := url.URL{Scheme: "file", Path: uriPath, RawQuery: "mode=rw&_pragma=busy_timeout%28500%29&_txlock=immediate"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, fmt.Errorf("open cache: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := migrate(db); err != nil {
		return nil, errors.Join(fmt.Errorf("initialize cache: %w", err), db.Close())
	}
	return &Store{db: db}, nil
}

func privateFile(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		return f.Close()
	}
	if !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("cache path is not a regular file")
	}
	if info.Mode().Perm()&0o077 != 0 {
		return os.Chmod(path, 0o600)
	}
	return nil
}

func migrate(db *sql.DB) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if _, err := tx.ExecContext(ctx, `
			CREATE TABLE search_evidence (scope TEXT PRIMARY KEY, batch BLOB NOT NULL) STRICT;
			CREATE TABLE edition_metadata (isbn TEXT PRIMARY KEY, expires_at INTEGER NOT NULL, metadata BLOB NOT NULL) STRICT;
			CREATE TABLE source_checks (site TEXT PRIMARY KEY, checked_at INTEGER NOT NULL, diagnostic BLOB NOT NULL) STRICT;
			PRAGMA user_version = 1;
		`); err != nil {
			return err
		}
	case 1:
	default:
		return fmt.Errorf("unsupported cache schema version %d", version)
	}
	return tx.Commit()
}

func scope(key Key) string {
	q := key.Query
	// Canonical ISBN and title are separate modes; display, ranking and refresh don't change retrieval scope.
	text := ""
	if q.ISBN == "" {
		text = relevance.NormalizeTurkish(q.Text)
	}
	var b strings.Builder
	for _, field := range [...]string{
		key.Site, text, q.ISBN, relevance.NormalizeTurkish(q.Author), relevance.NormalizeTurkish(q.Publisher), q.Format, q.Collectible,
		relevance.NormalizeTurkish(key.City), relevance.NormalizeTurkish(key.District), strconv.Itoa(q.Limit),
	} {
		b.WriteString(strconv.Itoa(len(field)))
		b.WriteByte(':')
		b.WriteString(field)
	}
	return b.String()
}

// Lookup returns only the exact scope requested. A partial hit or an expired
// observation cannot establish complete coverage.
func (s *Store) Lookup(ctx context.Context, key Key, now time.Time) (Entry, error) {
	var data []byte
	err := s.db.QueryRowContext(ctx, "SELECT batch FROM search_evidence WHERE scope = ?", scope(key)).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return Entry{}, nil
	}
	if err != nil {
		return Entry{}, fmt.Errorf("read cached search: %w", err)
	}
	var b offer.Batch
	if err := json.Unmarshal(data, &b); err != nil {
		return Entry{}, fmt.Errorf("decode cached search: %w", err)
	}
	if b.ConfirmedEmpty {
		if !now.Before(b.CheckedAt.Add(2 * time.Minute)) {
			return Entry{}, nil
		}
		return Entry{Fresh: b}, nil
	}
	entry := Entry{Fresh: b}
	entry.Fresh.Offers = b.Offers[:0]
	for _, row := range b.Offers {
		ttl := 5 * time.Minute
		if row.Condition == "new" {
			ttl = 15 * time.Minute
		}
		if !row.CheckedAt.IsZero() && now.Before(row.CheckedAt.Add(ttl)) {
			entry.Fresh.Offers = append(entry.Fresh.Offers, row)
		} else {
			entry.Fresh.Complete = false
			entry.Expired = append(entry.Expired, row)
		}
	}
	return entry, nil
}

// Put replaces the observations for a scope after successful retrieval. Empty
// batches without explicit evidence cannot overwrite cached data.
func (s *Store) Put(ctx context.Context, key Key, batch offer.Batch) error {
	if err := batch.Validate(); err != nil {
		return fmt.Errorf("validate cached search: %w", err)
	}
	if len(batch.Offers) == 0 && !batch.ConfirmedEmpty {
		return nil
	}
	data, err := json.Marshal(batch)
	if err != nil {
		return fmt.Errorf("encode cached search: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin cache write: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO search_evidence(scope, batch) VALUES (?, ?)
		ON CONFLICT(scope) DO UPDATE SET batch = excluded.batch`, scope(key), data); err != nil {
		return fmt.Errorf("write cached search: %w", err)
	}
	for _, row := range batch.Offers {
		if row.ISBN == "" || strings.TrimSpace(row.Title) == "" || row.CheckedAt.IsZero() || row.Set || row.Format == "set" {
			continue
		}
		isbn, err := offer.NormalizeISBN(row.ISBN)
		if err != nil || isbn != row.ISBN {
			continue
		}
		if declared, err := offer.NormalizeISBN(row.DeclaredISBN); err == nil && declared != isbn {
			continue
		}
		meta, err := json.Marshal(offer.ISBNMetadata{
			ISBN: isbn, Title: row.Title, Author: row.Author, Publisher: row.Publisher, Translator: row.Translator, Format: row.Format,
		})
		if err != nil {
			return fmt.Errorf("encode edition metadata: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO edition_metadata(isbn, expires_at, metadata) VALUES (?, ?, ?)
			ON CONFLICT(isbn) DO UPDATE SET expires_at = excluded.expires_at, metadata = excluded.metadata
			WHERE excluded.expires_at > edition_metadata.expires_at`, isbn, row.CheckedAt.Add(metadataTTL).UnixNano(), meta); err != nil {
			return fmt.Errorf("write edition metadata: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit cached search: %w", err)
	}
	return nil
}

// Metadata returns unexpired edition metadata for an explicit canonical ISBN,
// independently of any offer's price or availability.
func (s *Store) Metadata(ctx context.Context, isbn string, now time.Time) (*offer.ISBNMetadata, error) {
	canonical, err := offer.NormalizeISBN(isbn)
	if err != nil || canonical != isbn {
		return nil, nil
	}
	var data []byte
	err = s.db.QueryRowContext(ctx, "SELECT metadata FROM edition_metadata WHERE isbn = ? AND expires_at > ?", isbn, now.UnixNano()).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read edition metadata: %w", err)
	}
	var meta offer.ISBNMetadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("decode edition metadata: %w", err)
	}
	return &meta, nil
}

// Record saves a diagnostic without writing arbitrary provider messages or URLs.
func (s *Store) Record(ctx context.Context, check Check) error {
	switch check.Method {
	case "http", "http-proxy", "blood", "blood-proxy", "firecrawl":
	default:
		check.Method = ""
	}
	switch check.Outcome {
	case scraper.Offers:
		check.Reason = ""
	case scraper.ConfirmedEmpty:
		check.Reason = "Sonuç bulunmadığı doğrulandı."
	case scraper.NoMatch:
		check.Reason = "Arama ölçütlerine uyan teklif yok."
	case scraper.Timeout:
		check.Reason = "Zaman aşımı."
	case scraper.Denied:
		check.Reason = "Erişim reddedildi."
	case scraper.RateLimited:
		check.Reason = "İstek sınırı aşıldı."
	case scraper.LayoutChanged:
		check.Reason = "Sayfa yapısı tanınmadı."
	case scraper.Unverifiable:
		check.Reason = "Teklifler doğrulanamadı."
	case scraper.MissingConfig:
		if check.Reason != "Blood Browser bulunamadı." {
			check.Reason = "Bağlantı yapılandırması eksik veya geçersiz."
		}
	default:
		check.Outcome = scraper.Failed
		check.Reason = "Bağlantı başarısız."
	}
	data, err := json.Marshal(check)
	if err != nil {
		return fmt.Errorf("encode source check: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO source_checks(site, checked_at, diagnostic) VALUES (?, ?, ?)
		ON CONFLICT(site) DO UPDATE SET checked_at = excluded.checked_at, diagnostic = excluded.diagnostic
		WHERE excluded.checked_at >= source_checks.checked_at`, check.Site, check.CheckedAt.UnixNano(), data); err != nil {
		return fmt.Errorf("write source check: %w", err)
	}
	return nil
}

// Last returns the latest site diagnostic or sql.ErrNoRows if none was recorded.
func (s *Store) Last(ctx context.Context, site string) (Check, error) {
	var data []byte
	if err := s.db.QueryRowContext(ctx, "SELECT diagnostic FROM source_checks WHERE site = ?", site).Scan(&data); err != nil {
		return Check{}, fmt.Errorf("read source check: %w", err)
	}
	var check Check
	if err := json.Unmarshal(data, &check); err != nil {
		return Check{}, fmt.Errorf("decode source check: %w", err)
	}
	return check, nil
}

func (s *Store) Close() error { return s.db.Close() }
