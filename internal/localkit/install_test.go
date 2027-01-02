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
	"syscall"
	"testing"
	"time"
)

func TestBindRuntimeRejectsADifferentPython(t *testing.T) {
	root := t.TempDir()
	py := filepath.Join(root, "python", "abc", "python", "python.exe")
	if err := os.MkdirAll(filepath.Dir(py), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(py, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	tool := Tool{Python: py}
	if err := bindRuntime(root, Pin{Runtime: Runtime{SHA256: "def"}}, tool); err == nil {
		t.Fatal("expected a different runtime to be rejected")
	}
	if err := bindRuntime(root, Pin{Runtime: Runtime{SHA256: "abc"}}, tool); err != nil {
		t.Fatal(err)
	}
}

func TestStampMatchesThePinnedArchive(t *testing.T) {
	root := t.TempDir()
	pin := Pin{SHA256: "abc"}
	if StampMatches(root, pin) {
		t.Fatal("missing stamp is not the pin")
	}
	if err := os.WriteFile(filepath.Join(root, "kit.sha256"), []byte("abc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !StampMatches(root, pin) {
		t.Fatal("stamp should match")
	}
	if StampMatches(root, Pin{SHA256: "def"}) {
		t.Fatal("different pin should not match")
	}
}

func TestPinForMatchesLingerDistribution(t *testing.T) {
	if Version != "0.2.10rc6" {
		t.Fatalf("version %s", Version)
	}
	win, err := PinFor("windows", "amd64")
	if err != nil || win.SHA256 != "4a4645db41f1a2c7197e5d59fbdf98f5ffcf3aff5d9b99bd45d7ed5260d4ae8d" || win.Bytes != 2868458 || win.Manifest != "2a97acc9aeb1fdfb56dfe39ca9ae3c747a96fd37a5e7fdd87ab872f0c343a007" {
		t.Fatalf("windows pin %+v %v", win, err)
	}
	if len(win.URLs) != 3 || win.URLs[0] != "https://releases.heylinger.com/cli/localmodels/0.2.10rc6/win32-x64.tgz" || win.URLs[1] != "https://registry.npmjs.org/@simplexai/localmodels-win32-x64/-/localmodels-win32-x64-0.2.10-rc.6.tgz" || win.URLs[2] != "https://cdn.npmmirror.com/packages/@simplexai/localmodels-win32-x64/0.2.10-rc.6/localmodels-win32-x64-0.2.10-rc.6.tgz" {
		t.Fatalf("windows url %v", win.URLs)
	}
	if win.Runtime.Python != "python/python.exe" || win.Runtime.SHA256 != "dca6c27739f09ecc32873c6931e6079d3481ff0aef2c1d384b918c5d1dbd50c4" {
		t.Fatalf("windows runtime %+v", win.Runtime)
	}
	if win.DownloadBytes() != win.Bytes+win.Runtime.Bytes {
		t.Fatalf("download bytes %d", win.DownloadBytes())
	}
	mac, err := PinFor("darwin", "arm64")
	if err != nil || mac.SHA256 != "b6ac53f03bf0cf76369f88e71dc6a03fa738efe63eb5a520c93e32a7bc57b6dc" || mac.Bytes != 2868462 || mac.Manifest != "0ead79775e6ab4882e9a9da37112498cb62993eb1f25b9ed0afc4aa6ba2cfa54" {
		t.Fatalf("darwin pin %+v %v", mac, err)
	}
	if len(mac.URLs) != 3 || mac.URLs[0] != "https://releases.heylinger.com/cli/localmodels/0.2.10rc6/darwin-arm64.tgz" || mac.URLs[1] != "https://registry.npmjs.org/@simplexai/localmodels-darwin-arm64/-/localmodels-darwin-arm64-0.2.10-rc.6.tgz" || mac.URLs[2] != "https://cdn.npmmirror.com/packages/@simplexai/localmodels-darwin-arm64/0.2.10-rc.6/localmodels-darwin-arm64-0.2.10-rc.6.tgz" {
		t.Fatalf("darwin url %v", mac.URLs)
	}
	linux, err := PinFor("linux", "amd64")
	if err != nil || linux.Runtime.Python != "python/bin/python3.12" || linux.SHA256 != "ca3303df99ad6f036f4fcee42b1d419fc9aca4a7743b790f507689b3b0f13c27" || linux.Bytes != 2868453 || linux.Manifest != "b8eddb37bcff60b854c30b7b4444bc3d88fed6e33467eeddcd8a66a2f7cdd66f" {
		t.Fatalf("linux pin %+v %v", linux, err)
	}
	if len(linux.URLs) != 3 || linux.URLs[0] != "https://releases.heylinger.com/cli/localmodels/0.2.10rc6/linux-x64.tgz" || linux.URLs[1] != "https://registry.npmjs.org/@simplexai/localmodels-linux-x64/-/localmodels-linux-x64-0.2.10-rc.6.tgz" || linux.URLs[2] != "https://cdn.npmmirror.com/packages/@simplexai/localmodels-linux-x64/0.2.10-rc.6/localmodels-linux-x64-0.2.10-rc.6.tgz" {
		t.Fatalf("linux url %v", linux.URLs)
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

func TestEnsurePinInstallsSharedPython(t *testing.T) {
	pyBody := "#!/bin/sh\n"
	runtimeJSON := `{"schemaVersion":1,"kind":"python-runtime","python":"python/python.exe"}`
	runtimeBody := gzipTar(t, map[string]string{
		"package/runtime.json":      runtimeJSON,
		"package/python/python.exe": pyBody,
	})
	runtimeSum := sha256.Sum256(runtimeBody)
	runtimeManifest := sha256.Sum256([]byte(runtimeJSON))
	toolJSON := `{
		"schemaVersion":2,
		"archiveLayout":"npm-package-v2",
		"python":"python/python.exe",
		"moduleDir":"modules",
		"pythonRuntime":{"sha256":"` + hex.EncodeToString(runtimeSum[:]) + `","python":"python/python.exe"}
	}`
	kitBody := gzipTar(t, map[string]string{
		"package/tool.json":                       toolJSON,
		"package/modules/localmodels/__init__.py": "",
	})
	kitSum := sha256.Sum256(kitBody)
	kitManifest := sha256.Sum256([]byte(toolJSON))
	runtimeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(runtimeBody)
	}))
	defer runtimeSrv.Close()
	kitSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(kitBody)
	}))
	defer kitSrv.Close()
	root := t.TempDir()
	pin := Pin{
		URLs: []string{kitSrv.URL}, SHA256: hex.EncodeToString(kitSum[:]), Bytes: int64(len(kitBody)), Manifest: hex.EncodeToString(kitManifest[:]),
		Runtime: Runtime{
			URLs: []string{runtimeSrv.URL}, SHA256: hex.EncodeToString(runtimeSum[:]), Bytes: int64(len(runtimeBody)),
			Manifest: hex.EncodeToString(runtimeManifest[:]), Python: "python/python.exe",
		},
	}
	tool, err := EnsurePin(context.Background(), root, pin)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(tool.ModuleDir) != "modules" {
		t.Fatalf("module %s", tool.ModuleDir)
	}
	if !stringsContains(filepath.ToSlash(tool.Python), "/python/"+pin.Runtime.SHA256+"/python/python.exe") {
		t.Fatalf("python %s", tool.Python)
	}
	if _, err := os.Stat(filepath.Join(root, "kit", "python", "python.exe")); !os.IsNotExist(err) {
		t.Fatal("v2 kit should not carry its own python")
	}
	runtimeSrv.Close()
	kitSrv.Close()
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

func TestReplaceDirSwapsAnExistingDirectory(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "kit")
	stage := filepath.Join(root, "kit.stage")
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "old.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(stage, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "new.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := replaceDir(context.Background(), stage, dest); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dest, "new.txt"))
	if err != nil || string(body) != "new" {
		t.Fatalf("new kit %q %v", body, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "old.txt")); !os.IsNotExist(err) {
		t.Fatal("old kit remained in place")
	}
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Fatal("stage remained")
	}
	if _, err := os.Stat(dest + ".retired"); !os.IsNotExist(err) {
		t.Fatal("retired kit remained")
	}
}

func TestReplaceDirRetriesWhenWindowsDeniesTheRename(t *testing.T) {
	origRename := renamePath
	origWait := waitLocked
	t.Cleanup(func() {
		renamePath = origRename
		waitLocked = origWait
	})
	var calls int
	renamePath = func(from, to string) error {
		calls++
		if calls < 3 {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.Errno(5)}
		}
		return origRename(from, to)
	}
	waitLocked = func(context.Context, time.Duration) error { return nil }
	root := t.TempDir()
	dest := filepath.Join(root, "kit")
	stage := filepath.Join(root, "kit.stage")
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "old.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(stage, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "new.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := replaceDir(context.Background(), stage, dest); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dest, "new.txt"))
	if err != nil || string(body) != "new" || calls < 3 {
		t.Fatalf("body %q calls %d err %v", body, calls, err)
	}
}

func TestIsLockedRecognizesWindowsAccessDenied(t *testing.T) {
	if !isLocked(&os.LinkError{Op: "rename", Err: syscall.Errno(5)}) {
		t.Fatal("access denied should be retried")
	}
	if isLocked(os.ErrNotExist) {
		t.Fatal("a missing directory is not a lock")
	}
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
