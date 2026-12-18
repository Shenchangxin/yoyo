package localkit

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// Tool 是解开之后的工具包：自带的 Python，以及 localmodels 模块目录。
type Tool struct {
	Python    string
	ModuleDir string
	Root      string
}

// CodeChecksum 是归档摘要和钉死值不一致。
const CodeChecksum = "CHECKSUM_MISMATCH"

// ChecksumError 表示下载到的归档没有通过钉死的 SHA256。
type ChecksumError struct {
	Got  string
	Want string
}

func (e ChecksumError) Error() string {
	return fmt.Sprintf("%s: archive sha256 %s, pin %s", CodeChecksum, e.Got, e.Want)
}

// Progress 是准备工具包时的一步。Phase 是 download、verify 或 extract。
// Name 是推理引擎。Source 是当前正在连接的下载源。
type Progress struct {
	Phase  string
	Name   string
	Path   string
	Source string
	Done   int64
	Total  int64
}

// Ensure 在 root 下准备工具包。摘要文件和钉死值一致、并且 python 还在时直接复用。
// 环境变量 YOYO_LOCALMODELS_PYTHON 与 YOYO_LOCALMODELS_MODULE 同时是绝对路径时，用那一份，不下载。
func Ensure(ctx context.Context, root string) (Tool, error) {
	return EnsureProgress(ctx, root, nil)
}

// EnsureProgress 与 Ensure 相同，并在下载、校验、解包时回调进度。report 可以是 nil。
func EnsureProgress(ctx context.Context, root string, report func(Progress)) (Tool, error) {
	return EnsureProgressRegion(ctx, root, "", report)
}

// EnsureProgressRegion 把 region 里的镜像排在前面。region 为空时保持钉死的顺序。
func EnsureProgressRegion(ctx context.Context, root, region string, report func(Progress)) (Tool, error) {
	if tool, ok, err := devTool(); err != nil || ok {
		return tool, err
	}
	pin, err := PinFor(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return Tool{}, err
	}
	pin.URLs = OrderByRegion(region, pin.URLs)
	if pin.Runtime.SHA256 != "" {
		pin.Runtime.URLs = OrderByRegion(region, pin.Runtime.URLs)
	}
	return ensurePin(ctx, root, pin, report)
}

// OrderByRegion 把同一份文件在 region 里的地址排到前面，其余地址仍保留。
func OrderByRegion(region string, urls []string) []string {
	if region != "cn" {
		region = "global"
	}
	var first, rest []string
	for _, raw := range urls {
		if sourceRegion(raw) == region {
			first = append(first, raw)
		} else {
			rest = append(rest, raw)
		}
	}
	return append(first, rest...)
}

func sourceRegion(raw string) string {
	host := strings.ToLower(hostOf(raw))
	for _, domain := range []string{"npmmirror.com", "aliyun.com", "goproxy.cn"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return "cn"
		}
	}
	return "global"
}

// EnsurePin 用调用方给的 pin 准备工具包。测试用它换成短归档。
func EnsurePin(ctx context.Context, root string, pin Pin) (Tool, error) {
	return ensurePin(ctx, root, pin, nil)
}

func ensurePin(ctx context.Context, root string, pin Pin, report func(Progress)) (Tool, error) {
	if err := ctx.Err(); err != nil {
		return Tool{}, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return Tool{}, err
	}
	kit := filepath.Join(root, "kit")
	if tool, ok := reused(kit, pin); ok {
		tool.Root = root
		return tool, nil
	}
	total := pin.DownloadBytes()
	var base int64
	if pin.Runtime.SHA256 != "" {
		if err := ensureRuntime(ctx, root, pin.Runtime, func(done, _ int64, source string) {
			notify(report, Progress{Phase: "download", Name: "Python", Path: root, Source: source, Done: done, Total: total})
		}); err != nil {
			return Tool{}, err
		}
		base = pin.Runtime.Bytes
	}
	name := EngineLabel
	archive := filepath.Join(root, "kit.tgz")
	if err := download(ctx, archive, pin, func(done, _ int64, source string) {
		notify(report, Progress{Phase: "download", Name: name, Path: root, Source: source, Done: base + done, Total: total})
	}); err != nil {
		return Tool{}, err
	}
	notify(report, Progress{Phase: "verify", Name: name, Path: root, Done: total, Total: total})
	stage := filepath.Join(root, "kit.stage")
	if err := removeRetry(ctx, stage); err != nil {
		return Tool{}, err
	}
	notify(report, Progress{Phase: "extract", Name: name, Path: root, Done: total, Total: total})
	if err := extractPackage(archive, stage); err != nil {
		return Tool{}, err
	}
	tool, err := readTool(stage)
	if err != nil {
		return Tool{}, err
	}
	if err := bindRuntime(root, pin, tool); err != nil {
		return Tool{}, err
	}
	if pin.Manifest != "" {
		sum, err := fileSHA256(filepath.Join(stage, "tool.json"))
		if err != nil {
			return Tool{}, err
		}
		if sum != pin.Manifest {
			return Tool{}, ChecksumError{Got: sum, Want: pin.Manifest}
		}
	}
	// Windows 上目录还在时，rename 到同名会直接 Access is denied，不是“已存在”。先挪开旧目录。
	if err := replaceDir(ctx, stage, kit); err != nil {
		return Tool{}, err
	}
	if err := os.WriteFile(filepath.Join(root, "kit.sha256"), []byte(pin.SHA256+"\n"), 0o644); err != nil {
		return Tool{}, err
	}
	tool, err = readTool(kit)
	if err != nil {
		return Tool{}, err
	}
	if err := bindRuntime(root, pin, tool); err != nil {
		return Tool{}, err
	}
	tool.Root = root
	return tool, nil
}

// bindRuntime 确认工具包指向的 python 真的在磁盘上。
// tool.json 必须指向这次钉死的那份运行时，不能指到旁边另一份目录。
func bindRuntime(root string, pin Pin, tool Tool) error {
	if _, err := os.Stat(tool.Python); err != nil {
		return fmt.Errorf("localmodels kit is missing python")
	}
	if pin.Runtime.SHA256 == "" {
		return nil
	}
	want := filepath.Join(root, "python", pin.Runtime.SHA256)
	if !within(want, tool.Python) {
		return errors.New("localmodels tool.json points at a different python runtime")
	}
	return nil
}

func devTool() (Tool, bool, error) {
	python := strings.TrimSpace(os.Getenv("YOYO_LOCALMODELS_PYTHON"))
	module := strings.TrimSpace(os.Getenv("YOYO_LOCALMODELS_MODULE"))
	if python == "" && module == "" {
		return Tool{}, false, nil
	}
	if python == "" || module == "" || !filepath.IsAbs(python) || !filepath.IsAbs(module) {
		return Tool{}, false, errors.New("YOYO_LOCALMODELS_PYTHON and YOYO_LOCALMODELS_MODULE must both be absolute paths")
	}
	return Tool{Python: python, ModuleDir: module}, true, nil
}

// StampMatches 为真表示 root 里记下的归档摘要就是这份 pin。摘要文件没有，或和 pin 不同，都是旧包或还没装过。
func StampMatches(root string, pin Pin) bool {
	if strings.TrimSpace(pin.SHA256) == "" {
		return false
	}
	stamp, err := os.ReadFile(filepath.Join(root, "kit.sha256"))
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(stamp)) == strings.ToLower(strings.TrimSpace(pin.SHA256))
}

func reused(kit string, pin Pin) (Tool, bool) {
	if !StampMatches(filepath.Dir(kit), pin) {
		return Tool{}, false
	}
	tool, err := readTool(kit)
	if err != nil {
		return Tool{}, false
	}
	if _, err := os.Stat(tool.Python); err != nil {
		return Tool{}, false
	}
	return tool, true
}

// ensureRuntime 把 Python 解到 root/python/<归档摘要>。摘要和 python 都在时直接复用，升级工具包不再重下运行时。
func ensureRuntime(ctx context.Context, root string, rt Runtime, report func(done, total int64, source string)) error {
	dir := filepath.Join(root, "python", rt.SHA256)
	if runtimeReady(dir, rt) {
		if report != nil {
			report(rt.Bytes, rt.Bytes, "")
		}
		return nil
	}
	archive := filepath.Join(root, "python.tgz")
	pin := Pin{URLs: rt.URLs, SHA256: rt.SHA256, Bytes: rt.Bytes, Manifest: rt.Manifest}
	if err := download(ctx, archive, pin, report); err != nil {
		return err
	}
	stage := filepath.Join(root, "python.stage")
	if err := removeRetry(ctx, stage); err != nil {
		return err
	}
	if err := extractPackage(archive, stage); err != nil {
		return err
	}
	if rt.Manifest != "" {
		sum, err := fileSHA256(filepath.Join(stage, "runtime.json"))
		if err != nil {
			return err
		}
		if sum != rt.Manifest {
			return ChecksumError{Got: sum, Want: rt.Manifest}
		}
	}
	py := filepath.Join(stage, filepath.FromSlash(rt.Python))
	if _, err := os.Stat(py); err != nil {
		return fmt.Errorf("python runtime is missing %s", rt.Python)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	return replaceDir(ctx, stage, dir)
}

// replaceDir 用 stage 换掉 dest。dest 已存在时先改名为旁边的 retired，再把 stage 换进去。
// 换失败会把 retired 移回去。Windows 上杀毒软件或刚退出的进程会短时间锁住目录，锁住就等一会儿再试。
func replaceDir(ctx context.Context, stage, dest string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := os.Stat(dest); errors.Is(err, os.ErrNotExist) {
		return renameRetry(ctx, stage, dest)
	} else if err != nil {
		return err
	}
	retired := dest + ".retired"
	if err := removeRetry(ctx, retired); err != nil {
		return err
	}
	if err := renameRetry(ctx, dest, retired); err != nil {
		return err
	}
	if err := renameRetry(ctx, stage, dest); err != nil {
		if back := renameRetry(context.Background(), retired, dest); back != nil {
			return fmt.Errorf("%w (restore %s: %v)", err, dest, back)
		}
		return err
	}
	_ = removeRetry(context.Background(), retired)
	return nil
}

// replaceWait 是目录被锁住时最多再等多久。测试可以把它改短。
var replaceWait = 15 * time.Second

var (
	renamePath = os.Rename
	removeTree = os.RemoveAll
	waitLocked = func(ctx context.Context, pause time.Duration) error {
		timer := time.NewTimer(pause)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	}
)

func renameRetry(ctx context.Context, from, to string) error {
	return retryLocked(ctx, func() error { return renamePath(from, to) })
}

func removeRetry(ctx context.Context, path string) error {
	return retryLocked(ctx, func() error { return removeTree(path) })
}

func retryLocked(ctx context.Context, op func() error) error {
	wait := 50 * time.Millisecond
	deadline := time.Now().Add(replaceWait)
	var last error
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := op()
		if err == nil {
			return nil
		}
		last = err
		if !isLocked(err) || !time.Now().Before(deadline) {
			return err
		}
		pause := wait
		if remain := time.Until(deadline); pause > remain {
			pause = remain
		}
		if pause <= 0 {
			return last
		}
		if err := waitLocked(ctx, pause); err != nil {
			return err
		}
		if wait < time.Second {
			wait *= 2
		}
	}
}

// isLocked 在 Windows 的 Access is denied、共享冲突，以及 POSIX 的 EACCES / EPERM 时为真。
// 这种错误过一会儿会消失。别的错误原样返回。
func isLocked(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	switch int(errno) {
	case int(syscall.EPERM), int(syscall.EACCES), 5, 16, 32, 33:
		return true
	default:
		return false
	}
}

func runtimeReady(dir string, rt Runtime) bool {
	if rt.Manifest != "" {
		sum, err := fileSHA256(filepath.Join(dir, "runtime.json"))
		if err != nil || sum != rt.Manifest {
			return false
		}
	}
	_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rt.Python)))
	return err == nil
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return u.Host
}

func notify(report func(Progress), p Progress) {
	if report != nil {
		report(p)
	}
}

func downloadClient() *http.Client {
	return &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		ExpectContinueTimeout: time.Second,
	}}
}

// 和 Linger 的 downloadVerified 同一档：6 秒后低于 1 MiB/s、并且照这个速度还要 25 秒以上，就换镜像。
type transferLimits struct {
	slowAfter   time.Duration
	minBps      float64
	minRemain   time.Duration
	idle        time.Duration
	maxAttempts int
}

func kitLimits() transferLimits {
	return transferLimits{slowAfter: 6 * time.Second, minBps: 1 << 20, minRemain: 25 * time.Second, idle: 60 * time.Second, maxAttempts: 4}
}

type slowError struct{ bps float64 }

func (e slowError) Error() string { return "download is too slow" }

var errStalled = errors.New("download stalled")

func download(ctx context.Context, dest string, pin Pin, report func(done, total int64, source string)) error {
	return transfer(ctx, dest, pin, report, kitLimits())
}

func transfer(ctx context.Context, dest string, pin Pin, report func(done, total int64, source string), lim transferLimits) error {
	if lim.maxAttempts <= 0 {
		lim.maxAttempts = 1
	}
	urls := append([]string(nil), pin.URLs...)
	var last error
	type sample struct {
		url string
		bps float64
	}
	var measured []sample
	compared := false
	for round := 0; round < lim.maxAttempts; round++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(urls) == 0 {
			break
		}
		next := make([]string, 0, len(urls))
		for i, raw := range urls {
			allowSlow := !compared && i < len(urls)-1
			bps, err := downloadOne(ctx, dest, raw, pin, report, lim, allowSlow)
			if err == nil {
				return nil
			}
			last = err
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var slow slowError
			var bad ChecksumError
			switch {
			case errors.As(err, &slow):
				measured = append(measured, sample{url: raw, bps: bps})
				next = append(next, raw)
			case errors.As(err, &bad):
				// 摘要不对就换源，不再对这个地址重试。
			default:
				next = append(next, raw)
			}
		}
		urls = next
		if compared || len(measured) == 0 {
			break
		}
		compared = true
		bestURL, bestBps := measured[0].url, measured[0].bps
		for _, item := range measured[1:] {
			if item.bps > bestBps {
				bestURL, bestBps = item.url, item.bps
			}
		}
		primary := measured[0].bps
		if bestURL != urls[0] && (primary <= 0 || bestBps >= primary*1.5) {
			rest := make([]string, 0, len(urls))
			for _, raw := range urls {
				if raw != bestURL {
					rest = append(rest, raw)
				}
			}
			urls = append([]string{bestURL}, rest...)
		}
	}
	if last == nil {
		last = errors.New("localmodels kit has no download url")
	}
	return last
}

func downloadOne(ctx context.Context, dest, raw string, pin Pin, report func(done, total int64, source string), lim transferLimits, allowSlow bool) (float64, error) {
	source := hostOf(raw)
	if report != nil {
		report(0, pin.Bytes, source)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "yoyo-localmodels/"+Version)
	res, err := downloadClient().Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("download %s: %s", raw, res.Status)
	}
	tmp := dest + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	limit := pin.Bytes
	if limit <= 0 {
		if res.ContentLength > 0 {
			limit = res.ContentLength
		} else {
			limit = 64 << 20
		}
	}
	h := sha256.New()
	buf := make([]byte, 32<<10)
	var n int64
	windowStart := time.Now()
	var window int64
	idle := lim.idle
	if idle <= 0 {
		idle = 60 * time.Second
	}
	fail := func(e error) (float64, error) {
		_ = f.Close()
		_ = os.Remove(tmp)
		_ = res.Body.Close()
		return 0, e
	}
	for {
		if err = ctx.Err(); err != nil {
			return fail(err)
		}
		var got int
		got, err = readIdle(ctx, res.Body, buf, idle)
		if got > 0 {
			if _, werr := f.Write(buf[:got]); werr != nil {
				return fail(werr)
			}
			_, _ = h.Write(buf[:got])
			n += int64(got)
			window += int64(got)
			if report != nil {
				report(n, limit, source)
			}
			if n > limit {
				return fail(fmt.Errorf("download %s exceeded %d bytes", raw, limit))
			}
			if allowSlow && lim.slowAfter > 0 && time.Since(windowStart) >= lim.slowAfter {
				elapsed := time.Since(windowStart).Seconds()
				if elapsed < 0.001 {
					elapsed = 0.001
				}
				rate := float64(window) / elapsed
				if rate < lim.minBps {
					remainFor := time.Duration(0)
					if rate > 0 {
						remainFor = time.Duration(float64(limit-n) / rate * float64(time.Second))
					}
					if rate <= 0 || remainFor > lim.minRemain {
						_ = f.Close()
						_ = os.Remove(tmp)
						_ = res.Body.Close()
						return rate, slowError{bps: rate}
					}
				}
				window = 0
				windowStart = time.Now()
			}
		}
		if errors.Is(err, io.EOF) {
			err = nil
			break
		}
		if errors.Is(err, errStalled) {
			return fail(err)
		}
		if err != nil {
			return fail(err)
		}
	}
	closeErr := f.Close()
	if closeErr != nil {
		_ = os.Remove(tmp)
		return 0, closeErr
	}
	if n > limit {
		_ = os.Remove(tmp)
		return 0, fmt.Errorf("download %s exceeded %d bytes", raw, limit)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if pin.SHA256 != "" && sum != strings.ToLower(pin.SHA256) {
		_ = os.Remove(tmp)
		return 0, ChecksumError{Got: sum, Want: pin.SHA256}
	}
	return 0, os.Rename(tmp, dest)
}

func readIdle(ctx context.Context, r io.Reader, buf []byte, idle time.Duration) (int, error) {
	type got struct {
		n   int
		err error
	}
	ch := make(chan got, 1)
	go func() {
		n, err := r.Read(buf)
		ch <- got{n, err}
	}()
	timer := time.NewTimer(idle)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-timer.C:
		return 0, errStalled
	case item := <-ch:
		return item.n, item.err
	}
}

func extractPackage(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := pathInsidePackage(hdr.Name)
		if name == "" {
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		if !within(dest, target) {
			return fmt.Errorf("localmodels kit path escapes the kit: %s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		case tar.TypeSymlink, tar.TypeLink:
			return fmt.Errorf("localmodels kit refuses links: %s", hdr.Name)
		}
	}
}

// pathInsidePackage 取 npm 归档里 package/ 之下的相对路径。跳过归档自己的顶层目录项。
func pathInsidePackage(name string) string {
	name = strings.TrimPrefix(filepath.ToSlash(name), "./")
	if name == "package" || !strings.HasPrefix(name, "package/") {
		return ""
	}
	rel := strings.TrimPrefix(name, "package/")
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\x00") {
		return ""
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." || part == ".." {
			return ""
		}
	}
	return rel
}

func within(root, target string) bool {
	root = filepath.Clean(root)
	target = filepath.Clean(target)
	rel, err := filepath.Rel(root, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

type manifest struct {
	SchemaVersion int            `json:"schemaVersion"`
	ArchiveLayout string         `json:"archiveLayout"`
	Python        string         `json:"python"`
	ModuleDir     string         `json:"moduleDir"`
	Module        string         `json:"module_dir"`
	PythonRuntime *pythonRuntime `json:"pythonRuntime"`
}

type pythonRuntime struct {
	SHA256 string `json:"sha256"`
	Python string `json:"python"`
}

// Load 读取已经解开的工具包。python 不在磁盘上时仍然返回路径，由调用方再 Stat。
func Load(kit string) (Tool, error) {
	return readTool(kit)
}

func readTool(kit string) (Tool, error) {
	raw, err := os.ReadFile(filepath.Join(kit, "tool.json"))
	if err != nil {
		return Tool{}, fmt.Errorf("localmodels kit is missing tool.json: %w", err)
	}
	var doc manifest
	if err := json.Unmarshal(raw, &doc); err != nil {
		return Tool{}, err
	}
	module := doc.ModuleDir
	if module == "" {
		module = doc.Module
	}
	if module == "" {
		return Tool{}, errors.New("localmodels tool.json needs python and moduleDir")
	}
	moduleDir := filepath.Join(kit, filepath.FromSlash(module))
	if !within(kit, moduleDir) {
		return Tool{}, errors.New("localmodels tool.json points outside the kit")
	}
	// 0.2.0 起 python 在旁边的运行时目录里，tool.json 的 python 字段指的是那一份，不是工具包自己。
	if doc.SchemaVersion == 2 && doc.ArchiveLayout == "npm-package-v2" && doc.PythonRuntime != nil && doc.PythonRuntime.SHA256 != "" {
		rel := doc.PythonRuntime.Python
		if rel == "" {
			rel = doc.Python
		}
		if rel == "" {
			return Tool{}, errors.New("localmodels tool.json needs python and moduleDir")
		}
		runtimeDir := filepath.Join(filepath.Dir(kit), "python", doc.PythonRuntime.SHA256)
		python := filepath.Join(runtimeDir, filepath.FromSlash(rel))
		if !within(runtimeDir, python) {
			return Tool{}, errors.New("localmodels tool.json points outside the kit")
		}
		return Tool{Python: python, ModuleDir: moduleDir}, nil
	}
	if doc.Python == "" {
		return Tool{}, errors.New("localmodels tool.json needs python and moduleDir")
	}
	python := filepath.Join(kit, filepath.FromSlash(doc.Python))
	if !within(kit, python) {
		return Tool{}, errors.New("localmodels tool.json points outside the kit")
	}
	return Tool{Python: python, ModuleDir: moduleDir}, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
