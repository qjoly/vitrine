package app

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"

	"github.com/qjoly/vitrine/internal/store"
)

// ParseUpload turns an uploaded file (zip or single document) into artifact files.
func (s *Service) ParseUpload(name string, data []byte) (map[string][]byte, error) {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".zip") || bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return s.unzip(data)
	}
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	if base == "" || base == "." || base == "/" {
		base = "index.html"
	}
	if ext := strings.ToLower(path.Ext(base)); ext == ".html" || ext == ".htm" {
		base = "index.html"
	}
	if int64(len(data)) > s.Cfg.MaxFileSize {
		return nil, &Error{Status: 413, Code: "too_large", Message: "file is too large"}
	}
	return map[string][]byte{base: data}, nil
}

func (s *Service) unzip(data []byte) (map[string][]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, BadRequest("invalid zip archive")
	}
	files := map[string][]byte{}
	var total int64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		p := strings.ReplaceAll(f.Name, "\\", "/")
		base := path.Base(p)
		if strings.HasPrefix(p, "__MACOSX/") || base == ".DS_Store" || base == "Thumbs.db" {
			continue
		}
		if int64(f.UncompressedSize64) > s.Cfg.MaxFileSize {
			return nil, &Error{Status: 413, Code: "too_large", Message: fmt.Sprintf("%s is too large", p)}
		}
		rc, err := f.Open()
		if err != nil {
			return nil, BadRequest("cannot read %s", p)
		}
		b, err := io.ReadAll(io.LimitReader(rc, s.Cfg.MaxFileSize+1))
		rc.Close()
		if err != nil {
			return nil, BadRequest("cannot read %s", p)
		}
		total += int64(len(b))
		if total > s.Cfg.MaxArtifactSize || int64(len(b)) > s.Cfg.MaxFileSize {
			return nil, &Error{Status: 413, Code: "too_large", Message: "archive is too large"}
		}
		files[p] = b
	}
	if len(files) == 0 {
		return nil, BadRequest("the archive is empty")
	}
	return stripCommonRoot(files), nil
}

// stripCommonRoot removes a single top-level folder shared by every file.
func stripCommonRoot(files map[string][]byte) map[string][]byte {
	root := ""
	for p := range files {
		dir, _, ok := strings.Cut(p, "/")
		if !ok {
			return files
		}
		if root == "" {
			root = dir
		} else if root != dir {
			return files
		}
	}
	out := make(map[string][]byte, len(files))
	for p, b := range files {
		out[strings.TrimPrefix(p, root+"/")] = b
	}
	return out
}

// WriteZip streams every file of a version as a zip archive.
func (s *Service) WriteZip(ctx context.Context, v *store.Version, w io.Writer) error {
	files, err := s.Store.ReadAll(ctx, v.ID)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(w)
	for p, b := range files {
		fw, err := zw.Create(p)
		if err != nil {
			return err
		}
		if _, err := fw.Write(b); err != nil {
			return err
		}
	}
	return zw.Close()
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func Slug(s string) string {
	s = strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if s == "" {
		return "artifact"
	}
	return clip(s, 60)
}
