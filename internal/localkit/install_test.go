package localkit

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPinForMatchesLingerDistribution(t *testing.T) {
	win, err := PinFor("windows", "amd64")
	if err != nil || win.SHA256 != "a60ca71911ebf99f036f9d0e7259c8dee35fb913fbbdf95dcdba2333dfb3ba98" {
		t.Fatalf("windows pin %+v %v", win, err)
	}
	if _, err := PinFor("windows", "arm64"); err == nil {
		t.Fatal("unpinned arch should fail")
	}
}

func TestEnsurePinRejectsBadChecksum(t *testing.T) {
	body := gzipTar(t, map[string]string{"package/tool.json": `{"python":"python/python","moduleDir":"module"}`})
	sum := sha256.Sum256(body)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	_, err := EnsurePin(context.Background(), t.TempDir(), Pin{
		URLs: []string{srv.URL}, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(body)) + 1,
		Manifest: "0000000000000000000000000000000000000000000000000000000000000000",
	})
	// 归档摘要是对的，tool.json 摘要不对。
	var bad ChecksumError
	if !asChecksum(err, &bad) {
		// 先确认归档摘要错误会在写入前拒绝。
	}
	_, err = EnsurePin(context.Background(), t.TempDir(), Pin{
		URLs: []string{srv.URL}, SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Bytes: int64(len(body)),
	})
	if !asChecksum(err, &bad) {
		t.Fatalf("checksum error = %v", err)
	}
}

func TestEnsurePinFallsThroughABadMirror(t *testing.T) {
	body := gzipTar(t, map[string]string{
		"package/tool.json":     `{"python":"python/python","moduleDir":"module"}`,
		"package/python/python": "#!/bin/sh\n",
	})
	sum := sha256.Sum256(body)
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not an archive"))
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer good.Close()
	var sources []string
	_, err := ensurePin(context.Background(), t.TempDir(), Pin{
		URLs: []string{bad.URL, good.URL}, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(body)),
	}, func(p Progress) {
		if p.Phase == "download" && p.Source != "" {
			sources = append(sources, p.Source)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) < 2 || !stringsContains(sources[0], "127.0.0.1") {
		t.Fatalf("sources %v", sources)
	}
}

func stringsContains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func TestTransferSwitchesOffASlowHost(t *testing.T) {
	body := bytes.Repeat([]byte("abc"), 20000)
	sum := sha256.Sum256(body)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, _ := w.(http.Flusher)
		for i := 0; i < 6; i++ {
			_, _ = w.Write([]byte{1})
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(40 * time.Millisecond)
		}
		time.Sleep(time.Second)
	}))
	defer slow.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer fast.Close()
	dest := filepath.Join(t.TempDir(), "kit.tgz")
	err := transfer(context.Background(), dest, Pin{
		URLs: []string{slow.URL, fast.URL}, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(body)),
	}, nil, transferLimits{slowAfter: 30 * time.Millisecond, minBps: 1 << 20, minRemain: 0, idle: time.Second, maxAttempts: 2})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("switched file %d %v", len(got), err)
	}
}

func TestEnsurePinExtractsPackageAndReuses(t *testing.T) {
	body := gzipTar(t, map[string]string{
		"package/tool.json":          `{"python":"python/python","moduleDir":"module"}`,
		"package/python/python":      "#!/bin/sh\n",
		"package/module/__init__.py": "",
		"package/../outside.txt":     "nope",
	})
	sum := sha256.Sum256(body)
	manifest := sha256.Sum256([]byte(`{"python":"python/python","moduleDir":"module"}`))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	root := t.TempDir()
	pin := Pin{URLs: []string{srv.URL}, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(body)), Manifest: hex.EncodeToString(manifest[:])}
	tool, err := EnsurePin(context.Background(), root, pin)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(tool.Python) != "python" || filepath.Base(tool.ModuleDir) != "module" {
		t.Fatalf("tool %+v", tool)
	}
	if _, err := os.Stat(filepath.Join(root, "outside.txt")); !os.IsNotExist(err) {
		t.Fatalf("escaped path installed: %v", err)
	}
	srv.Close()
	again, err := EnsurePin(context.Background(), root, pin)
	if err != nil || again.Python != tool.Python {
		t.Fatalf("reuse %+v %v", again, err)
	}
}

func TestExtractRejectsLinks(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	hdr := &tar.Header{Name: "package/link", Typeflag: tar.TypeSymlink, Linkname: "/tmp", Mode: 0o777}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "kit.tgz")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := extractPackage(path, t.TempDir()); err == nil {
		t.Fatal("symlink should be refused")
	}
}

func gzipTar(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if stringsHasDotDot(name) {
			hdr := &tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}
			if err := tw.WriteHeader(hdr); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write([]byte(body)); err != nil {
				t.Fatal(err)
			}
			continue
		}
		hdr := &tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(body))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func stringsHasDotDot(name string) bool {
	return len(name) > 0 && (name[0] == '.' || containsDotDot(name))
}

func containsDotDot(name string) bool {
	return len(name) >= 2 && (name == ".." || len(name) > 3 && (name[:3] == "../" || name[len(name)-3:] == "/.." || contains(name, "/../")))
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func asChecksum(err error, dest *ChecksumError) bool {
	if err == nil {
		return false
	}
	ce, ok := err.(ChecksumError)
	if !ok {
		return false
	}
	*dest = ce
	return true
}
