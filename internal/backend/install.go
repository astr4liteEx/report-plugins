package backend

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	rptplugins "github.com/astr4liteEx/rpt-plugins"
)

// MaxDownload caps a backend download; the largest pinned one is far
// smaller.
const MaxDownload = 256 << 20

// PrivatePath is where Install puts backend name at version, and the second
// place Lookup looks: <data>/rpt-plugins/backends/<name>-<version>/<name>.
func PrivatePath(name, version string) string {
	return filepath.Join(DataDir(), "rpt-plugins", "backends", name+"-"+version, name)
}

// Install downloads a's archive, checks its sha256, and puts the executable
// at a.Path inside it at PrivatePath. It does nothing when one is already
// there, and says whether it installed.
func Install(ctx context.Context, client *http.Client, name, version string, a rptplugins.Asset) (string, bool, error) {
	if DataDir() == "" {
		return "", false, fmt.Errorf("no data folder: set XDG_DATA_HOME or HOME")
	}
	target := PrivatePath(name, version)
	if isExecutable(target) {
		return target, false, nil
	}
	body, err := download(ctx, client, a.URL)
	if err != nil {
		return "", false, fmt.Errorf("downloading %s %s: %w", name, version, err)
	}
	sum := sha256.Sum256(body)
	if got := hex.EncodeToString(sum[:]); got != a.SHA256 {
		return "", false, fmt.Errorf("%s %s: %s has sha256 %s, the versions file pins %s; nothing installed", name, version, a.URL, got, a.SHA256)
	}
	exe, err := extract(a.URL, body, a.Path)
	if err != nil {
		return "", false, fmt.Errorf("%s %s: %w", name, version, err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), "."+name+"-*")
	if err != nil {
		return "", false, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(exe); err != nil {
		tmp.Close()
		return "", false, err
	}
	if err := tmp.Chmod(0o755); err != nil {
		tmp.Close()
		return "", false, err
	}
	if err := tmp.Close(); err != nil {
		return "", false, err
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return "", false, err
	}
	return target, true, nil
}

func download(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "rpt-plugins-setup/"+rptplugins.Pins().Repo)
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, MaxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(body) > MaxDownload {
		return nil, fmt.Errorf("%s is over %d MiB", url, MaxDownload>>20)
	}
	return body, nil
}

// extract is the file at member inside the archive the URL names (.tar.gz,
// .tgz or .zip), or the body itself for anything else.
func extract(url string, body []byte, member string) ([]byte, error) {
	member = path.Clean(strings.TrimPrefix(member, "./"))
	switch {
	case strings.HasSuffix(url, ".tar.gz") || strings.HasSuffix(url, ".tgz"):
		gz, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if path.Clean(strings.TrimPrefix(h.Name, "./")) == member && h.Typeflag == tar.TypeReg {
				return io.ReadAll(io.LimitReader(tr, MaxDownload))
			}
		}
	case strings.HasSuffix(url, ".zip"):
		zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if path.Clean(f.Name) == member && f.Mode().IsRegular() {
				r, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer r.Close()
				return io.ReadAll(io.LimitReader(r, MaxDownload))
			}
		}
	default:
		return body, nil
	}
	return nil, fmt.Errorf("%s holds no file %s", url, member)
}
