package pgdump

import (
	"archive/tar"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/backup"
)

func TestFileNames(t *testing.T) {
	at := time.Date(2026, 12, 31, 3, 4, 5, 0, clock.Jakarta)
	for store, want := range map[string]string{
		"Toko Maju & Jaya": "toko-maju-jaya-20261231-030405-pre-wipe.sabackup",
		"店":                "toko-20261231-030405-pre-wipe.sabackup",
	} {
		name := fileName(store, at.UTC(), entity.BackupPreWipe)
		if name != want {
			t.Errorf("%q: %s", store, name)
		}
		if b, ok := parseName(name); !ok || b.Kind != entity.BackupPreWipe || !b.CreatedAt.Equal(at) {
			t.Errorf("%s: %+v %v", name, b, ok)
		}
	}
}

func TestNamesStayInTheFolder(t *testing.T) {
	root := t.TempDir()
	s, err := New(Config{Dir: filepath.Join(root, "backups"), UploadDir: filepath.Join(root, "uploads")})
	if err != nil {
		t.Fatal(err)
	}
	good := "toko-20261231-030405-manual.sabackup"
	if err := os.WriteFile(filepath.Join(root, good), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if list, err := s.List(); err != nil || len(list) != 0 {
		t.Fatalf("no folder yet: %v, %v", list, err)
	}
	for _, name := range []string{"../" + good, good, "", ".", "x.txt", "/etc/passwd"} {
		if _, _, err := s.Open(name); !errors.Is(err, backup.ErrNotFound) {
			t.Errorf("open %q: %v", name, err)
		}
		if err := s.Delete(name); !errors.Is(err, backup.ErrNotFound) {
			t.Errorf("delete %q: %v", name, err)
		}
	}
	for _, name := range []string{"uploads/../../evil", "uploads//etc/passwd", "other/a.png"} {
		if rel, ok := uploadPath(&tar.Header{Name: name, Typeflag: tar.TypeReg}); ok && rel != "etc/passwd" {
			t.Errorf("%s goes to %s", name, rel)
		}
	}
	if _, err := New(Config{Dir: filepath.Join(root, "uploads", "b"), UploadDir: filepath.Join(root, "uploads")}); err == nil {
		t.Error("backups inside the public uploads")
	}
}

func TestExpired(t *testing.T) {
	var list []entity.Backup
	// Newest first: one a day, 100 days back from 31 December.
	for i := range 100 {
		at := time.Date(2026, 12, 31, 2, 0, 0, 0, clock.Jakarta).AddDate(0, 0, -i)
		list = append(list, entity.Backup{Name: at.Format("0102"), Kind: entity.BackupDaily, CreatedAt: at})
	}
	list = append(list, entity.Backup{Name: "mine", Kind: entity.BackupManual, CreatedAt: time.Unix(0, 0)})
	gone := expired(list, 14)
	for _, kept := range []string{"1231", "1218", "1201", "1101", "1001", "mine"} {
		if slices.Contains(gone, kept) {
			t.Errorf("%s is deleted", kept)
		}
	}
	for _, old := range []string{"1217", "1130", "0930"} {
		if !slices.Contains(gone, old) {
			t.Errorf("%s stays", old)
		}
	}
	if fmt.Sprint(expired(list[:5], 14)) != "[]" {
		t.Error("too few to delete any")
	}
}

func TestDamagedFilesAreRefused(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x"+Ext)
	for _, content := range []string{"", "not a tar", strings.Repeat("\x00", 2048)} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := unpack(path, dir); !errors.Is(err, errDamaged) {
			t.Errorf("%.10q: %v", content, err)
		}
	}
}
