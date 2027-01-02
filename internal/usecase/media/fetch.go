package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"

	"golang.org/x/image/webp"

	"sa-ecommerce/server/internal/pkg/apperror"
)

// web reads images from elsewhere. Their addresses come from outside, so it
// stays off this server's own network, and follows no redirect there.
func web(local bool) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second}
	if !local {
		d.Control = func(_, address string, _ syscall.RawConn) error {
			at, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			if ip := at.Addr().Unmap(); !ip.IsGlobalUnicast() || ip.IsPrivate() {
				return errors.New("not a public address")
			}
			return nil
		}
	}
	return &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// ownKey is the key of an image the store keeps itself.
func (u *Usecase) ownKey(link string) (string, bool) {
	bases := []string{u.url}
	for _, r := range u.places.All() {
		if r.ImageURL() != "" {
			bases = append(bases, r.ImageURL())
		}
	}
	for _, b := range bases {
		if key, ok := strings.CutPrefix(link, b+"/"); ok && imageKey.MatchString(key) {
			return key, true
		}
	}
	return "", false
}

func (u *Usecase) FetchImage(ctx context.Context, link string) ([]byte, error) {
	var body io.ReadCloser
	if key, ok := u.ownKey(link); ok {
		var err error
		if body, _, err = u.disk.Get(ctx, key); err != nil {
			if body, _, _, err = u.OpenImage(ctx, key); err != nil {
				return nil, err
			}
		}
	} else {
		if !strings.HasPrefix(link, "https://") && !(u.local && strings.HasPrefix(link, "http://")) {
			return nil, apperror.New(apperror.ImageInvalid, "image must be an https link")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
		if err != nil {
			return nil, apperror.New(apperror.ImageInvalid, "unreadable image link")
		}
		res, err := u.web.Do(req)
		if err != nil {
			return nil, apperror.New(apperror.ImageInvalid, "the image cannot be reached").WithCause(err)
		}
		if body = res.Body; res.StatusCode != http.StatusOK {
			_ = body.Close()
			return nil, apperror.New(apperror.ImageInvalid, fmt.Sprintf("the image answered %d", res.StatusCode))
		}
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, MaxImageBytes+1))
	if err != nil {
		return nil, apperror.New(apperror.ImageInvalid, "the image cannot be read").WithCause(err)
	}
	if _, err := CheckImage(data); err != nil {
		return nil, err
	}
	return data, nil
}

// PlainImage makes a WebP a JPEG, for those who take no WebP. data is an image
// that CheckImage passed.
func PlainImage(data []byte) ([]byte, string, error) {
	kind := http.DetectContentType(data)
	if kind != "image/webp" {
		return data, kind, nil
	}
	src, err := webp.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	// A JPEG has nothing to see through.
	dst := image.NewRGBA(src.Bounds())
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 90}); err != nil {
		return nil, "", err
	}
	return out.Bytes(), "image/jpeg", nil
}
