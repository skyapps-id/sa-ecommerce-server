// Package pgdump makes backups with PostgreSQL's own tools and keeps them on
// local disk (RFC 0025 §2). One file holds a manifest, the database and the
// uploads.
package pgdump

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/slug"
	"sa-ecommerce/server/internal/ports/backup"
)

var _ backup.Store = (*Store)(nil)

const (
	// Ext is a backup file's extension; inside it is a plain tar.
	Ext = ".sabackup"

	format        = 1
	manifestEntry = "manifest.json"
	dumpEntry     = "database.dump"
	uploadsPrefix = "uploads/"
	stampLayout   = "20060102-150405"
	maxSlug       = 40
	// lockKey is the advisory lock of whoever makes or restores a backup.
	lockKey = 72_025_001
	// keepMonths keeps the first daily backup of that many months.
	keepMonths = 12
)

type Config struct {
	DatabaseURL string
	Dir         string
	UploadDir   string
	// KeepDaily is how many daily backups stay.
	KeepDaily int
	// Container runs the tools inside this Docker container, for a development
	// machine without the server's version of them.
	Container string
}

type Store struct{ cfg Config }

// New refuses a folder inside the uploads: those are public.
func New(cfg Config) (*Store, error) {
	var err error
	if cfg.Dir, err = filepath.Abs(cfg.Dir); err != nil {
		return nil, err
	}
	if cfg.UploadDir, err = filepath.Abs(cfg.UploadDir); err != nil {
		return nil, err
	}
	if rel, err := filepath.Rel(cfg.UploadDir, cfg.Dir); err == nil && filepath.IsLocal(rel) {
		return nil, fmt.Errorf("BACKUP_DIR %s is inside UPLOAD_DIR, which everyone can read", cfg.Dir)
	}
	return &Store{cfg: cfg}, nil
}

// Manifest is the first entry of the file.
type Manifest struct {
	Format    int               `json:"format"`
	Kind      entity.BackupKind `json:"kind"`
	CreatedAt time.Time         `json:"created_at"`
	Store     string            `json:"store"`
	// Schema is the last migration applied.
	Schema     string `json:"schema"`
	DumpBytes  int64  `json:"dump_bytes"`
	DumpSHA256 string `json:"dump_sha256"`
	Uploads    int    `json:"uploads"`
}

func (s *Store) Create(ctx context.Context, kind entity.BackupKind, storeName string) (*entity.Backup, error) {
	db, err := sql.Open("pgx", s.cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	unlock, err := lock(ctx, db)
	if err != nil {
		return nil, err
	}
	defer unlock()

	m := Manifest{Format: format, Kind: kind, CreatedAt: clock.Now().Truncate(time.Second), Store: storeName}
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(max(version), '') FROM migrations").Scan(&m.Schema); err != nil {
		return nil, fmt.Errorf("read schema version: %w", err)
	}
	// Backups hold every customer and password hash: only this user reads them.
	if err := os.MkdirAll(s.cfg.Dir, 0o700); err != nil {
		return nil, err
	}
	dump, err := os.CreateTemp(s.cfg.Dir, ".dump-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(dump.Name())
	defer dump.Close()
	sum := sha256.New()
	if err := s.run(ctx, "pg_dump", nil, io.MultiWriter(dump, sum), "--format=custom", "--no-owner", "--no-acl"); err != nil {
		return nil, err
	}
	m.DumpSHA256 = hex.EncodeToString(sum.Sum(nil))
	if m.DumpBytes, err = dump.Seek(0, io.SeekCurrent); err != nil {
		return nil, err
	}
	if err := s.verify(ctx, dump); err != nil {
		return nil, err
	}

	name := fileName(storeName, m.CreatedAt, kind)
	path := filepath.Join(s.cfg.Dir, name)
	// Names go by the second, and a small database is dumped in less.
	for {
		if _, err := os.Stat(path); err != nil {
			break
		}
		m.CreatedAt = m.CreatedAt.Add(time.Second)
		name = fileName(storeName, m.CreatedAt, kind)
		path = filepath.Join(s.cfg.Dir, name)
	}
	if err := s.pack(path+".tmp", m, dump); err != nil {
		_ = os.Remove(path + ".tmp")
		return nil, err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return nil, err
	}
	if kind == entity.BackupDaily {
		if err := s.rotate(); err != nil {
			return nil, fmt.Errorf("backup made, old ones not deleted: %w", err)
		}
	}
	return s.stat(name)
}

// lock is held by the connection, so it ends with this process at the latest.
func lock(ctx context.Context, db *sql.DB) (func(), error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	var ok bool
	err = conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", lockKey).Scan(&ok)
	if err == nil && !ok {
		err = backup.ErrBusy
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return func() {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", lockKey)
		_ = conn.Close()
	}, nil
}

// verify has pg_restore read the dump's table of contents.
func (s *Store) verify(ctx context.Context, dump *os.File) error {
	if _, err := dump.Seek(0, io.SeekStart); err != nil {
		return err
	}
	var toc bytes.Buffer
	if err := s.run(ctx, "pg_restore", dump, &toc, "--list"); err != nil {
		return err
	}
	if !strings.Contains(toc.String(), "TABLE DATA public migrations") {
		return errors.New("the dump has no store data")
	}
	return nil
}

func (s *Store) pack(path string, m Manifest, dump *os.File) (err error) {
	uploads, err := s.uploads()
	if err != nil {
		return err
	}
	m.Uploads = len(uploads)
	manifest, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if _, err := dump.Seek(0, io.SeekStart); err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
	}()
	tw := tar.NewWriter(out)
	if err := entry(tw, manifestEntry, int64(len(manifest)), m.CreatedAt, bytes.NewReader(manifest)); err != nil {
		return err
	}
	if err := entry(tw, dumpEntry, m.DumpBytes, m.CreatedAt, dump); err != nil {
		return err
	}
	for _, rel := range uploads {
		if err := s.packUpload(tw, rel); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return out.Sync()
}

func (s *Store) packUpload(tw *tar.Writer, rel string) error {
	f, err := os.Open(filepath.Join(s.cfg.UploadDir, rel))
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	return entry(tw, uploadsPrefix+filepath.ToSlash(rel), st.Size(), st.ModTime(), f)
}

func entry(tw *tar.Writer, name string, size int64, at time.Time, r io.Reader) error {
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: size, ModTime: at, Format: tar.FormatPAX}); err != nil {
		return err
	}
	_, err := io.Copy(tw, r)
	return err
}

// uploads are the files of the upload folder, relative to it. Links are left
// out: they may lead anywhere.
func (s *Store) uploads() ([]string, error) {
	var out []string
	err := filepath.WalkDir(s.cfg.UploadDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == s.cfg.UploadDir && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(s.cfg.UploadDir, path)
		out = append(out, rel)
		return err
	})
	return out, err
}

var namePattern = regexp.MustCompile(`^[a-z0-9-]+-(\d{8}-\d{6})-(daily|manual|pre-wipe|pre-restore)\` + Ext + `$`)

// fileName is <store>-<yyyyMMdd-HHmmss>-<kind>.sabackup, in WIB.
func fileName(store string, at time.Time, kind entity.BackupKind) string {
	name := slug.Make(store)
	if len(name) > maxSlug {
		name = strings.TrimRight(name[:maxSlug], "-")
	}
	if name == "" {
		name = "toko"
	}
	return fmt.Sprintf("%s-%s-%s%s", name, at.In(clock.Jakarta).Format(stampLayout), kind, Ext)
}

func parseName(name string) (entity.Backup, bool) {
	m := namePattern.FindStringSubmatch(name)
	if m == nil {
		return entity.Backup{}, false
	}
	at, err := time.ParseInLocation(stampLayout, m[1], clock.Jakarta)
	return entity.Backup{Name: name, Kind: entity.BackupKind(m[2]), CreatedAt: at}, err == nil
}

// stat accepts plain backup names only, so a name never leaves the folder.
func (s *Store) stat(name string) (*entity.Backup, error) {
	b, ok := parseName(name)
	if !ok {
		return nil, backup.ErrNotFound
	}
	st, err := os.Lstat(filepath.Join(s.cfg.Dir, name))
	if errors.Is(err, fs.ErrNotExist) || err == nil && !st.Mode().IsRegular() {
		return nil, backup.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	b.Bytes = st.Size()
	return &b, nil
}

func (s *Store) List() ([]entity.Backup, error) {
	files, err := os.ReadDir(s.cfg.Dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	out := []entity.Backup{}
	for _, f := range files {
		if b, err := s.stat(f.Name()); err == nil {
			out = append(out, *b)
		}
	}
	slices.SortFunc(out, newestFirst)
	return out, nil
}

func (s *Store) Open(name string) (io.ReadSeekCloser, *entity.Backup, error) {
	b, err := s.stat(name)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(filepath.Join(s.cfg.Dir, name))
	return f, b, err
}

func (s *Store) Delete(name string) error {
	if _, err := s.stat(name); err != nil {
		return err
	}
	return os.Remove(filepath.Join(s.cfg.Dir, name))
}

// rotate deletes old daily backups. Those people asked for, or that undo
// something, stay until someone deletes them.
func (s *Store) rotate() error {
	list, err := s.List()
	if err != nil {
		return err
	}
	for _, name := range expired(list, s.cfg.KeepDaily) {
		if err := s.Delete(name); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Expired(names []string) []string {
	if s.cfg.KeepDaily < 1 {
		return nil
	}
	var list []entity.Backup
	for _, name := range names {
		if b, ok := parseName(name); ok {
			list = append(list, b)
		}
	}
	slices.SortFunc(list, newestFirst)
	return expired(list, s.cfg.KeepDaily)
}

func newestFirst(a, b entity.Backup) int { return b.CreatedAt.Compare(a.CreatedAt) }

// expired are the daily backups beyond the newest keep, except the first of
// each of the last months. list has the newest first.
func expired(list []entity.Backup, keep int) []string {
	firsts := map[string]string{}
	var months []string
	for _, b := range list {
		if b.Kind != entity.BackupDaily {
			continue
		}
		month := b.CreatedAt.In(clock.Jakarta).Format("2006-01")
		if firsts[month] == "" {
			months = append(months, month)
		}
		firsts[month] = b.Name
	}
	monthly := map[string]bool{}
	for _, m := range months[:min(keepMonths, len(months))] {
		monthly[firsts[m]] = true
	}
	var out []string
	n := 0
	for _, b := range list {
		if b.Kind != entity.BackupDaily {
			continue
		}
		if n++; n > keep && !monthly[b.Name] {
			out = append(out, b.Name)
		}
	}
	return out
}

func (s *Store) RemoveUploads(ctx context.Context, name string) error {
	f, _, err := s.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	for ctx.Err() == nil {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		rel, ok := uploadPath(h)
		if !ok {
			continue
		}
		if err := os.Remove(filepath.Join(s.cfg.UploadDir, rel)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return ctx.Err()
}

// uploadPath is where an entry belongs in the upload folder; a path that
// would leave it is refused.
func uploadPath(h *tar.Header) (string, bool) {
	name, ok := strings.CutPrefix(h.Name, uploadsPrefix)
	if !ok || h.Typeflag != tar.TypeReg {
		return "", false
	}
	rel := filepath.FromSlash(name)
	return rel, filepath.IsLocal(rel)
}
