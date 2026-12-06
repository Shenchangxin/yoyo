package localmodels

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Shenchangxin/yoyo/internal/localkit"
)

const regionSchema = "simplex.region/v1"

// regionName 决定权重从哪里下。SIMPLEX_REGION 为 cn 或 global 时用它。
// 否则用还没过期的 runtime/region.json。都没有时再探一次 npm 和 npmmirror，谁先答完用谁。
func regionName(ctx context.Context, file string) string {
	if region, ok := forcedRegion(); ok {
		return region
	}
	if region, ok := cachedRegion(file, time.Now()); ok {
		return region
	}
	region, measured := probeRegion(ctx)
	if measured && (region == "cn" || region == "global") {
		_ = writeRegion(file, region)
	}
	return region
}

func forcedRegion() (string, bool) {
	switch strings.TrimSpace(os.Getenv("SIMPLEX_REGION")) {
	case "cn", "global":
		return strings.TrimSpace(os.Getenv("SIMPLEX_REGION")), true
	default:
		return "", false
	}
}

func cachedRegion(file string, now time.Time) (string, bool) {
	region, _, ok := cachedRecordAt(file, now)
	return region, ok
}

func cachedRecord(file string) (string, string, bool) {
	return cachedRecordAt(file, time.Now())
}

func cachedRecordAt(file string, now time.Time) (string, string, bool) {
	info, err := os.Lstat(file)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return "", "", false
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return "", "", false
	}
	var doc struct {
		Schema     string `json:"schema"`
		Region     string `json:"region"`
		ResolvedAt string `json:"resolved_at"`
		Method     string `json:"method"`
		Samples    string `json:"samples"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Schema != regionSchema {
		return "", "", false
	}
	if doc.Region != "cn" && doc.Region != "global" {
		return "", "", false
	}
	// 工具包写入的探测带有各下载源的测速，不能因为没有我们自己的标记就丢掉。
	if doc.Method == "user" || doc.Method == "env" {
		return doc.Region, doc.Method, true
	}
	at, err := time.Parse(time.RFC3339, doc.ResolvedAt)
	if err != nil {
		return "", "", false
	}
	limit := 6 * time.Hour
	if doc.Method == "fallback" {
		limit = time.Hour
	}
	if now.Sub(at) < 0 || now.Sub(at) >= limit {
		return "", "", false
	}
	return doc.Region, doc.Method, true
}

const probeSamples = "tarball"

func writeRegion(file, region string) error {
	// 已经有一份记录时不覆盖。工具包把 ModelScope / Hugging Face 的测速写在这里。
	if _, _, ok := cachedRecord(file); ok {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	body, err := json.Marshal(map[string]string{
		"schema":      regionSchema,
		"region":      region,
		"resolved_at": time.Now().UTC().Format(time.RFC3339),
		"method":      "probe",
		"samples":     probeSamples,
	})
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(body, '\n'), 0o644)
}

// probeTarget 和 Linger 一样，最多读 1 MiB 的同一个 tarball，比的是吞吐而不是谁先返回响应头。
const probeTarget = 1 << 20

var probeURLs = []probeHit{
	{region: "global", url: "https://registry.npmjs.org/pnpm/-/pnpm-11.7.0.tgz"},
	{region: "cn", url: "https://cdn.npmmirror.com/packages/pnpm/11.7.0/pnpm-11.7.0.tgz"},
}

type probeHit struct {
	region  string
	url     string
	bytes   int64
	elapsed time.Duration
}

// probeRegion 最多测三轮。两边都没答时返回 global，并且 measured 为假，调用方不要把这次写进缓存。
func probeRegion(ctx context.Context) (string, bool) {
	wins := map[string]int{}
	var last []probeHit
	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			break
		}
		hits, timedOut := probeOnce(ctx)
		hits = sortProbe(hits)
		if len(hits) == 0 || hits[0].bytes <= 0 {
			if attempt == 0 {
				return "global", false
			}
			continue
		}
		last = hits
		wins[hits[0].region]++
		if attempt == 0 && timedOut && len(hits) > 1 && decisiveProbe(hits[0], hits[1]) {
			return hits[0].region, true
		}
		if wins[hits[0].region] >= 2 {
			return hits[0].region, true
		}
	}
	if len(last) == 0 || last[0].bytes <= 0 {
		return "global", false
	}
	return last[0].region, true
}

func probeOnce(ctx context.Context) ([]probeHit, bool) {
	round, cancel := context.WithCancel(ctx)
	defer cancel()
	var timedOut atomic.Bool
	timer := time.AfterFunc(4*time.Second, func() {
		timedOut.Store(true)
		cancel()
	})
	defer timer.Stop()
	hits := make([]probeHit, len(probeURLs))
	var wg sync.WaitGroup
	for i, target := range probeURLs {
		wg.Add(1)
		go func(i int, target probeHit) {
			defer wg.Done()
			hits[i] = measureProbe(round, target, func() { cancel() })
		}(i, target)
	}
	wg.Wait()
	return hits, timedOut.Load()
}

func measureProbe(ctx context.Context, target probeHit, full func()) probeHit {
	start := time.Now()
	hit := probeHit{region: target.region, url: target.url, bytes: -1, elapsed: 0}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.url, nil)
	if err != nil {
		hit.elapsed = time.Since(start)
		return hit
	}
	req.Header.Set("User-Agent", "yoyo-localmodels/"+localkit.Version)
	res, err := probeClient().Do(req)
	if err != nil {
		hit.elapsed = time.Since(start)
		return hit
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		hit.elapsed = time.Since(start)
		return hit
	}
	n, _ := io.Copy(io.Discard, io.LimitReader(res.Body, probeTarget))
	hit.bytes = n
	hit.elapsed = time.Since(start)
	if n >= probeTarget {
		full()
	}
	return hit
}

func probeClient() *http.Client {
	return &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	}}
}

func sortProbe(hits []probeHit) []probeHit {
	out := append([]probeHit(nil), hits...)
	for i := 1; i < len(out); i++ {
		j := i
		for j > 0 && probeLess(out[j], out[j-1]) {
			out[j], out[j-1] = out[j-1], out[j]
			j--
		}
	}
	return out
}

func probeLess(a, b probeHit) bool {
	if (a.bytes > 0) != (b.bytes > 0) {
		return a.bytes > 0
	}
	if a.bytes != b.bytes {
		return a.bytes > b.bytes
	}
	return a.elapsed < b.elapsed
}

func probeRate(hit probeHit) float64 {
	if hit.bytes <= 0 {
		return 0
	}
	ms := hit.elapsed.Milliseconds()
	if ms < 1 {
		ms = 1
	}
	return float64(hit.bytes*1000) / float64(ms)
}

// decisiveProbe 是 Linger 的第一轮短路：另一边没数据时 2 倍即可，否则要 4 倍，或 2 倍且至少 160 KiB/s。
func decisiveProbe(first, second probeHit) bool {
	if first.bytes <= 0 {
		return false
	}
	secondRate := probeRate(second)
	ratio := probeRate(first)
	if secondRate > 0 {
		ratio = probeRate(first) / secondRate
	} else {
		ratio = 1e9
	}
	if second.bytes <= 0 {
		return ratio >= 2
	}
	return ratio >= 4 || (ratio >= 2 && probeRate(first) >= 160*1024)
}
