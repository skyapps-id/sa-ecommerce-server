package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/storage"
	"sa-ecommerce/server/internal/storage/local"
)

// links are the store's, by what they start with.
type links map[string][]string

func (l links) ImageKeys(_ context.Context, base string) ([]string, error) { return l[base], nil }
func (l links) Rebase(_ context.Context, from, to string) error {
	l[to] = append(l[to], l[from]...)
	delete(l, from)
	return nil
}

type broken struct{ storage.Bucket }

func (broken) Put(context.Context, string, string, int64, io.Reader) error {
	return errors.New("no space")
}

func imageNo(n int) string { return fmt.Sprintf("products/2026/12/%036d.webp", n) }

func fill(t *testing.T, b storage.Bucket, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if err := b.Put(context.Background(), k, "", int64(len(k)), strings.NewReader(k)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMoveImages(t *testing.T) {
	const here = "http://toko.test/uploads"
	ctx := context.Background()
	disk, a, b := local.New(t.TempDir()), local.New(t.TempDir()), local.New(t.TempDir())
	open := place{"open", "https://cdn.test/img", a}
	closed := place{"closed", "", b}
	all := []storage.Remote{open, closed}
	fill(t, disk, imageNo(1), imageNo(2))
	fill(t, b, imageNo(3))
	// 4 is nowhere, and what is not an image is nobody's business.
	l := links{here: {imageNo(1), imageNo(2), imageNo(3), imageNo(4), "products/../secret.webp"}}

	var last entity.ImageMove
	progress := func(n entity.ImageMove) { last = n }
	if err := NewUsecase(disk, here, places{open, all}, l, true).MoveImages(ctx, progress); err != nil {
		t.Fatal(err)
	}
	if last != (entity.ImageMove{Total: 4, Done: 3, Missing: 1}) {
		t.Errorf("progress = %+v", last)
	}
	if got := keysIn(t, a); !slices.Equal(got, []string{imageNo(1), imageNo(2), imageNo(3)}) {
		t.Errorf("moved %v", got)
	}
	if len(l[here]) != 0 || len(l["https://cdn.test/img"]) != 5 {
		t.Errorf("links = %v", l)
	}
	if n := len(keysIn(t, disk)); n != 2 {
		t.Errorf("%d files left on disk, want both", n)
	}

	// On to one that visitors cannot read: this server passes them on.
	uc := NewUsecase(disk, here, places{closed, all}, l, true)
	if err := uc.MoveImages(ctx, progress); err != nil {
		t.Fatal(err)
	}
	if len(l[here]) != 5 || len(keysIn(t, b)) != 3 {
		t.Errorf("links = %v, files = %v", l, keysIn(t, b))
	}
	body, contentType, size, err := uc.OpenImage(ctx, imageNo(1))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(body)
	_ = body.Close()
	if string(data) != imageNo(1) || contentType != "image/webp" || size != int64(len(data)) {
		t.Errorf("opened %q, %s, %d", data, contentType, size)
	}
	for _, key := range []string{imageNo(9), "backups/a.sabackup", "../../etc/passwd", ""} {
		var ae *apperror.AppError
		if _, _, _, err := uc.OpenImage(ctx, key); !errors.As(err, &ae) || ae.BizCode != apperror.NotFound {
			t.Errorf("open %q: %v", key, err)
		}
	}

	// And home again, to an empty disk.
	fresh := local.New(t.TempDir())
	if err := NewUsecase(fresh, here, places{nil, all}, l, true).MoveImages(ctx, progress); err != nil {
		t.Fatal(err)
	}
	if n := len(keysIn(t, fresh)); n != 3 {
		t.Errorf("%d files came home, want 3", n)
	}
}

func TestMoveImagesKeepsLinksWhenItFails(t *testing.T) {
	const here = "http://toko.test/uploads"
	disk := local.New(t.TempDir())
	fill(t, disk, imageNo(1))
	l := links{here: {imageNo(1)}}
	full := place{"full", "https://cdn.test", broken{local.New(t.TempDir())}}
	uc := NewUsecase(disk, here, places{full, []storage.Remote{full}}, l, true)
	if err := uc.MoveImages(context.Background(), func(entity.ImageMove) {}); err == nil {
		t.Fatal("no error")
	}
	if len(l[here]) != 1 {
		t.Errorf("links = %v", l)
	}
	// Nor does an upload quietly go elsewhere.
	if _, err := uc.UploadImage(context.Background(), pngBytes(t)); err == nil {
		t.Error("uploaded to a bucket that is full")
	}
	if !bytes.Equal([]byte(strings.Join(keysIn(t, disk), "")), []byte(imageNo(1))) {
		t.Error("something else is on disk")
	}
}
