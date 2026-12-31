package pgdump

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"sa-ecommerce/server/internal/entity"
)

// ErrInUse: something else is connected to the database.
var ErrInUse = errors.New("the database is in use: stop the server first")

// Restore replaces the database with the backup at path, in one transaction: a
// failure leaves the old data. newest is the last migration this program
// knows. Only cmd/backup calls it, with the server stopped.
func (s *Store) Restore(ctx context.Context, path, newest string) (*Manifest, *entity.Backup, error) {
	db, err := sql.Open("pgx", s.cfg.DatabaseURL)
	if err != nil {
		return nil, nil, err
	}
	defer db.Close()

	if err := os.MkdirAll(s.cfg.Dir, 0o700); err != nil {
		return nil, nil, err
	}
	tmp, err := os.MkdirTemp(s.cfg.Dir, ".restore-*")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(tmp)
	m, dump, err := unpack(path, tmp)
	if err != nil {
		return nil, nil, err
	}
	defer dump.Close()
	if m.Schema > newest {
		return nil, nil, fmt.Errorf("the backup is from a newer version (%s): update the server first", m.Schema)
	}
	if err := s.verify(ctx, dump); err != nil {
		return nil, nil, err
	}
	if err := idle(ctx, db); err != nil {
		return nil, nil, err
	}

	// What is there now can be had back too.
	var used bool
	if err := db.QueryRowContext(ctx, "SELECT to_regclass('public.migrations') IS NOT NULL").Scan(&used); err != nil {
		return nil, nil, err
	}
	var before *entity.Backup
	if used {
		if before, err = s.Create(ctx, entity.BackupPreRestore, m.Store); err != nil {
			return nil, nil, fmt.Errorf("back up the present data: %w", err)
		}
	}
	unlock, err := lock(ctx, db)
	if err != nil {
		return nil, before, err
	}
	defer unlock()
	if err := s.replace(ctx, tmp, dump); err != nil {
		return nil, before, err
	}
	if err := s.restoreUploads(path); err != nil {
		return m, before, fmt.Errorf("the database is restored, the uploads are not: %w", err)
	}
	return m, before, nil
}

func idle(ctx context.Context, db *sql.DB) error {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid() AND backend_type = 'client backend'`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w (%d other connections)", ErrInUse, n)
	}
	return nil
}

func (s *Store) replace(ctx context.Context, tmp string, dump *os.File) error {
	if _, err := dump.Seek(0, io.SeekStart); err != nil {
		return err
	}
	// The whole script first: psql would commit half of it if pg_restore
	// stopped in the middle of a pipe.
	script, err := os.Create(filepath.Join(tmp, "restore.sql"))
	if err != nil {
		return err
	}
	defer script.Close()
	if err := s.run(ctx, "pg_restore", dump, script, "--no-owner", "--no-acl", "--file=-"); err != nil {
		return err
	}
	if _, err := script.Seek(0, io.SeekStart); err != nil {
		return err
	}
	// Everybody signs in again.
	in := io.MultiReader(strings.NewReader("DROP SCHEMA public CASCADE;\nCREATE SCHEMA public;\n"), script,
		strings.NewReader("\nDELETE FROM public.sessions;\n"))
	return s.run(ctx, "psql", in, io.Discard, "--no-psqlrc", "--quiet", "--single-transaction", "--set=ON_ERROR_STOP=1", "--file=-")
}

var errDamaged = errors.New("not a whole backup file")

// unpack checks the file and leaves its dump in dir.
func unpack(path, dir string) (*Manifest, *os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	h, err := tr.Next()
	if err != nil || h.Name != manifestEntry || h.Size > 1<<20 {
		return nil, nil, errDamaged
	}
	var m Manifest
	if err := json.NewDecoder(tr).Decode(&m); err != nil {
		return nil, nil, errDamaged
	}
	if m.Format != format {
		return nil, nil, fmt.Errorf("unknown backup format %d", m.Format)
	}
	if h, err = tr.Next(); err != nil || h.Name != dumpEntry {
		return nil, nil, errDamaged
	}
	dump, err := os.Create(filepath.Join(dir, dumpEntry))
	if err != nil {
		return nil, nil, err
	}
	sum := sha256.New()
	if _, err = io.Copy(io.MultiWriter(dump, sum), tr); err == nil && hex.EncodeToString(sum.Sum(nil)) != m.DumpSHA256 {
		err = errDamaged
	}
	// The uploads too, before anything is replaced.
	n := 0
	for err == nil {
		if h, err = tr.Next(); err == nil {
			if _, ok := uploadPath(h); ok {
				n++
			}
			_, err = io.Copy(io.Discard, tr)
		}
	}
	if errors.Is(err, io.EOF) {
		if err = nil; n != m.Uploads {
			err = errDamaged
		}
	}
	if err != nil {
		_ = dump.Close()
		return nil, nil, fmt.Errorf("%w: %w", errDamaged, err)
	}
	return &m, dump, nil
}

// restoreUploads puts the files back; newer ones stay, nothing links to them.
func (s *Store) restoreUploads(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	for {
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
		dst := filepath.Join(s.cfg.UploadDir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, tr)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
}
