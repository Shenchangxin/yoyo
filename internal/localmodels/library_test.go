package localmodels

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Shenchangxin/yoyo/internal/localkit"
)

func TestCommandEnvPutsTheKitOnPythonPath(t *testing.T) {
	env := commandEnv("state", "tools", `D:\kit\module`, "auto", `D:\runtime\region.json`, "")
	found, unbuffered, region, file, mirror := false, false, false, false, false
	for _, item := range env {
		switch item {
		case `PYTHONPATH=D:\kit\module`:
			found = true
		case "PYTHONUNBUFFERED=1":
			unbuffered = true
		case "SIMPLEX_REGION=auto":
			region = true
		case `SIMPLEX_REGION_FILE=D:\runtime\region.json`:
			file = true
		case "LOCALMODELS_ENGINE_MIRROR=" + EngineMirror:
			mirror = true
		}
	}
	if !found || !unbuffered || !region || !file || !mirror {
		t.Fatalf("env %v", env)
	}
}

func TestChildRegionLetsTheKitChooseUnlessTheUserDid(t *testing.T) {
	lib := Open(t.TempDir())
	defer lib.Close()
	if lib.childRegion() != "auto" {
		t.Fatal(lib.childRegion())
	}
	file := lib.regionFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	old := `{"schema":"simplex.region/v1","region":"cn","resolved_at":"` + time.Now().UTC().Format(time.RFC3339) + `","method":"probe","ecosystems":{"model_hub":{"region":"cn"}}}` + "\n"
	if err := os.WriteFile(file, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeRegion(file, "global"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(raw), "model_hub") {
		t.Fatal("kit region file was overwritten")
	}
	if lib.childRegion() != "auto" {
		t.Fatal("a probe must not force the kit")
	}
	user := `{"schema":"simplex.region/v1","region":"cn","resolved_at":"2020-01-01T00:00:00Z","method":"user"}` + "\n"
	if err := os.WriteFile(file, []byte(user), 0o644); err != nil {
		t.Fatal(err)
	}
	if lib.childRegion() != "cn" {
		t.Fatal(lib.childRegion())
	}
}

func TestNetworkTimeoutIsNotAToolFailure(t *testing.T) {
	err := fmt.Errorf("<urlopen error [WinError 10060] connection timed out>")
	if !transientDownload(err) {
		t.Fatal("expected a retry")
	}
	code, detail := classifyDownloadError(err)
	if code != "NETWORK_UNAVAILABLE" || !strings.Contains(detail, "再试") {
		t.Fatalf("%s %s", code, detail)
	}
}

func TestDecisiveProbeMatchesLinger(t *testing.T) {
	fast := probeHit{region: "cn", bytes: 1 << 20, elapsed: 500 * time.Millisecond}
	trickle := probeHit{region: "global", bytes: 8 << 10, elapsed: 4 * time.Second}
	if !decisiveProbe(fast, trickle) {
		t.Fatal("a fast mirror should win the first round")
	}
	if decisiveProbe(probeHit{bytes: 0}, fast) {
		t.Fatal("an empty sample is not decisive")
	}
}

func TestNoteLineReadsLibraryDownloadEvent(t *testing.T) {
	lib := Open(t.TempDir())
	defer lib.Close()
	lib.mu.Lock()
	lib.view.Models = []Model{{ID: "m:Q4", Name: "M", State: "absent"}}
	lib.overlays["m:Q4"] = overlay{state: "downloading"}
	lib.mu.Unlock()
	lib.noteLine("m:Q4", `{"schema":"localmodels.library-event/v1","event":"progress","phase":"download","step":"engine","done":500,"total":1000,"bytes_per_second":250,"source":"modelscope"}`)
	model := lib.snapshot().Models[0]
	if model.State != "downloading" || model.Phase != "download" || model.Step != "engine" || model.Source != "modelscope" || model.DoneBytes != 500 || model.TotalBytes != 1000 || model.BytesPerSecond != 250 || model.Progress != 0.5 {
		t.Fatalf("%+v", model)
	}
	lib.noteLine("m:Q4", `{"event":"progress","phase":"verify","done":9,"total":4}`)
	model = lib.snapshot().Models[0]
	if model.Phase != "verify" || model.DoneBytes != 500 || model.BytesPerSecond != 0 {
		t.Fatalf("verify kept last good bytes: %+v", model)
	}
	lib.noteLine("m:Q4", `{"event":"progress","phase":"download","step":"model","done":800,"total":1000,"bytes_per_second":100}`)
	model = lib.snapshot().Models[0]
	if model.Step != "model" || model.DoneBytes != 800 || model.BytesPerSecond != 100 {
		t.Fatalf("weights %+v", model)
	}
}

func TestNoteKitKeepsBytesWhileDownloading(t *testing.T) {
	lib := Open(t.TempDir())
	defer lib.Close()
	lib.noteKit(localkit.Progress{Phase: "download", Name: localkit.EngineLabel, Source: "registry.npmmirror.com", Done: 0, Total: 1000})
	kit := lib.snapshot().Kit
	if kit.State != "downloading" || kit.BytesTotal != 1000 || kit.Source != "registry.npmmirror.com" || kit.Engines != localkit.EngineLabel {
		t.Fatalf("%+v", kit)
	}
}

func TestArgumentsMatchLinger(t *testing.T) {
	got := strings.Join(Arguments("/base", Action{
		Name: ActionLoad, Model: "qwen3-4b:Q4_K_M", UnloadFirst: []string{"other:Q4"}, Force: true,
	}), " ")
	want := "-P -s -m localmodels library load qwen3-4b:Q4_K_M --unload other:Q4 --force --base-dir /base --jsonl"
	if got != want {
		t.Fatalf("args %s", got)
	}
	all := strings.Join(Arguments("/base", Action{Name: ActionUnloadAll}), " ")
	if all != "-P -s -m localmodels library unload --all --base-dir /base --json" {
		t.Fatalf("unload all %s", all)
	}
	if ValidModelID("-evil") || !ValidModelID("qwen3-4b:Q4_K_M") {
		t.Fatal("model id rule")
	}
}

func TestParseStatusUsesLastObjectAndHostFit(t *testing.T) {
	raw := []byte("warning: engine ready\n" + `{
		"schema":"localmodels.library-status/v1",
		"tool_version":"0.1.0-dev.111",
		"host":{"platform":"windows","arch":"amd64","ram_total_bytes":68719476736,"gpus":[{"name":"RTX 3060","total_bytes":12884901888,"free_bytes":1073741824}]},
		"models":[{"id":"m:Q4","name":"M","state":"idle","best_for_host":true,"suitability_rank":1,"estimated_tokens_per_second":45.5,"endpoint":{"api_key_file":"C:/secrets/key"}}]
	}`)
	_, host, models, _, err := ParseStatus(raw)
	if err != nil {
		t.Fatal(err)
	}
	if host.RAMTotal != 68719476736 || host.GPUs[0].FreeBytes != 1073741824 || host.GPUs[0].Name != "RTX 3060" {
		t.Fatalf("host %+v", host)
	}
	if !models[0].BestForHost || models[0].SuitabilityRank != 1 || models[0].EstimatedTPS != 45.5 || models[0].APIKeyFile != "C:/secrets/key" {
		t.Fatalf("model %+v", models[0])
	}
}

func TestOrderByRegionPutsTheChinaMirrorFirst(t *testing.T) {
	urls := []string{
		"https://releases.heylinger.com/cli/localmodels/kit.tgz",
		"https://registry.npmjs.org/@simplexai/localmodels-win32-x64/-/kit.tgz",
		"https://cdn.npmmirror.com/packages/@simplexai/localmodels-win32-x64/0.1.0/kit.tgz",
	}
	got := localkit.OrderByRegion("cn", urls)
	if len(got) != 3 || got[0] != urls[2] || got[1] != urls[0] || got[2] != urls[1] {
		t.Fatalf("order %v", got)
	}
	if back := localkit.OrderByRegion("global", urls); back[0] != urls[0] || back[2] != urls[2] {
		t.Fatalf("global order %v", back)
	}
}

func TestReadKeyFileRejectsRelativePaths(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api-key")
	if err := os.WriteFile(path, []byte(" sk-local \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if readKeyFile(path) != "sk-local" || readKeyFile("api-key") != "" {
		t.Fatalf("key %q", readKeyFile(path))
	}
}

func TestStatusWithoutAKitKeepsTheDefaultFolder(t *testing.T) {
	root := t.TempDir()
	lib := Open(root)
	defer lib.Close()
	view, err := lib.Status(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if view.Kit.State != "missing" || view.Kit.Path != root {
		t.Fatalf("kit %+v", view.Kit)
	}
}

func TestMissingModuleStaysOptional(t *testing.T) {
	root := t.TempDir()
	lib := OpenWith(root, errRunner{}, nil)
	defer lib.Close()
	lib.tool = localkit.Tool{Python: "python", ModuleDir: root}
	view, err := lib.Status(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if view.Kit.State != "failed" || view.Kit.Path != root || !strings.Contains(view.Kit.Detail, "No module named localmodels") {
		t.Fatalf("kit %+v", view.Kit)
	}
}

type errRunner struct{}

func (errRunner) Run(context.Context, Command, func(string)) (int, error) {
	return 1, fmt.Errorf("No module named localmodels")
}

func TestRefreshKeepsAReadyCatalog(t *testing.T) {
	root := t.TempDir()
	lib := OpenWith(root, errRunner{}, nil)
	defer lib.Close()
	lib.tool = localkit.Tool{Python: "python", ModuleDir: root}
	lib.view.Kit.State = "ready"
	lib.view.Models = []Model{{ID: "spark", Name: "Spark", State: "idle"}}
	view, err := lib.Status(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if view.Kit.State != "ready" || len(view.Models) != 1 || view.Models[0].ID != "spark" {
		t.Fatalf("catalog dropped: %+v models %v", view.Kit, view.Models)
	}
}

func TestRefreshJoinsAnInFlightStatus(t *testing.T) {
	root := t.TempDir()
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomicInt
	lib := OpenWith(root, scriptRunner{fn: func(args []string) (int, string) {
		if !contains(args, "status") {
			return 0, ""
		}
		if calls.add() == 1 {
			close(started)
			<-release
		}
		return 0, statusJSON("http://127.0.0.1:9/v1", "absent")
	}}, nil)
	defer lib.Close()
	lib.tool = localkit.Tool{Python: "python", ModuleDir: root}
	errCh := make(chan error, 2)
	go func() {
		_, err := lib.Status(context.Background(), true)
		errCh <- err
	}()
	<-started
	go func() {
		_, err := lib.Status(context.Background(), true)
		errCh <- err
	}()
	time.Sleep(50 * time.Millisecond)
	close(release)
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
	if calls.n != 1 {
		t.Fatalf("status ran %d times", calls.n)
	}
}

type atomicInt struct {
	mu sync.Mutex
	n  int
}

func (a *atomicInt) add() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.n++
	return a.n
}

func TestStatusDuringUpgradeDoesNotStartPython(t *testing.T) {
	block := make(chan struct{})
	var calls atomic.Int32
	root := t.TempDir()
	lib := OpenWith(root, scriptRunner{fn: func(args []string) (int, string) {
		if contains(args, "status") {
			calls.Add(1)
			return 0, statusJSON("http://127.0.0.1:9/v1", "absent")
		}
		return 0, ""
	}}, func(ctx context.Context) (localkit.Tool, error) {
		<-block
		if err := ctx.Err(); err != nil {
			return localkit.Tool{}, err
		}
		return localkit.Tool{Python: filepath.Join(root, "python"), ModuleDir: root}, nil
	})
	defer lib.Close()
	lib.tool = localkit.Tool{Python: filepath.Join(root, "python"), ModuleDir: root}
	if _, err := lib.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	view, err := lib.Status(context.Background(), true)
	if err != nil || view.Kit.State != "downloading" || calls.Load() != 0 {
		t.Fatalf("state %s calls %d err %v", view.Kit.State, calls.Load(), err)
	}
	close(block)
	waitUntil(t, func() bool {
		got, _ := lib.Status(context.Background(), false)
		return got.Kit.State == "ready" || got.Kit.State == "failed"
	})
}

func TestPrepareWaitsUntilPythonLeavesTheKit(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var inStatus atomic.Int32
	var overlapped atomic.Int32
	root := t.TempDir()
	lib := OpenWith(root, scriptRunner{fn: func(args []string) (int, string) {
		if !contains(args, "status") {
			return 0, ""
		}
		inStatus.Add(1)
		defer inStatus.Add(-1)
		once.Do(func() { close(started) })
		<-release
		return 0, statusJSON("http://127.0.0.1:9/v1", "absent")
	}}, func(context.Context) (localkit.Tool, error) {
		if inStatus.Load() != 0 {
			overlapped.Add(1)
		}
		return localkit.Tool{Python: filepath.Join(root, "python"), ModuleDir: root}, nil
	})
	defer lib.Close()
	lib.tool = localkit.Tool{Python: "python", ModuleDir: root}
	errCh := make(chan error, 1)
	go func() {
		_, err := lib.Status(context.Background(), true)
		errCh <- err
	}()
	<-started
	if _, err := lib.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	if overlapped.Load() != 0 {
		t.Fatal("update replaced the kit while python was still running")
	}
	close(release)
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		got, _ := lib.Status(context.Background(), false)
		return got.Kit.State == "ready" || got.Kit.State == "failed"
	})
	if overlapped.Load() != 0 {
		t.Fatal("update overlapped the kit python")
	}
}

func TestBrokenKitStaysAnUpdate(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "kit.sha256"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib := Open(root)
	defer lib.Close()
	got, err := lib.Status(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kit.State != "failed" || !got.Kit.Outdated || got.Kit.PinnedVersion == "" {
		t.Fatalf("kit %+v", got.Kit)
	}
}

func TestPrepareDropsKitLocksBeforeTheSwap(t *testing.T) {
	root := t.TempDir()
	orig := releaseKitDir
	var released string
	releaseKitDir = func(dir string) { released = dir }
	t.Cleanup(func() { releaseKitDir = orig })
	lib := OpenWith(root, scriptRunner{fn: func(args []string) (int, string) {
		if contains(args, "status") {
			return 0, statusJSON("http://127.0.0.1:9/v1", "absent")
		}
		return 0, ""
	}}, func(context.Context) (localkit.Tool, error) {
		if released != filepath.Join(root, "kit") {
			return localkit.Tool{}, fmt.Errorf("kit locks still held, released %q", released)
		}
		return localkit.Tool{Python: filepath.Join(root, "python"), ModuleDir: root}, nil
	})
	defer lib.Close()
	if _, err := lib.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		got, _ := lib.Status(context.Background(), false)
		return got.Kit.State == "ready" || got.Kit.State == "failed"
	})
	got, _ := lib.Status(context.Background(), false)
	if got.Kit.State != "ready" {
		t.Fatalf("kit %+v released %q", got.Kit, released)
	}
}

func TestUpgradeFailureKeepsTheInstalledKit(t *testing.T) {
	root := t.TempDir()
	lib := OpenWith(root, scriptRunner{fn: func(args []string) (int, string) {
		return 0, statusJSON("http://127.0.0.1:9/v1", "absent")
	}}, func(context.Context) (localkit.Tool, error) {
		return localkit.Tool{}, fmt.Errorf("rename kit.stage kit: Access is denied.")
	})
	defer lib.Close()
	lib.tool = localkit.Tool{Python: filepath.Join(root, "python"), ModuleDir: root}
	lib.view.Kit.State = "ready"
	if _, err := lib.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		got, _ := lib.Status(context.Background(), false)
		return got.Kit.State == "ready" && strings.Contains(got.Kit.Detail, "Access is denied")
	})
	got, _ := lib.Status(context.Background(), false)
	if got.Kit.State != "ready" || !strings.Contains(got.Kit.Detail, "Access is denied") {
		t.Fatalf("kit %+v", got.Kit)
	}
}

func TestPrepareReturnsWhileTheKitIsStillDownloading(t *testing.T) {
	t.Setenv("SIMPLEX_REGION", "global")
	block := make(chan struct{})
	root := t.TempDir()
	lib := OpenWith(root, scriptRunner{fn: func(args []string) (int, string) {
		if contains(args, "status") {
			return 0, statusJSON("http://127.0.0.1:9/v1", "absent")
		}
		return 0, ""
	}}, func(ctx context.Context) (localkit.Tool, error) {
		<-block
		if err := ctx.Err(); err != nil {
			return localkit.Tool{}, err
		}
		return localkit.Tool{Python: filepath.Join(root, "python"), ModuleDir: root}, nil
	})
	defer lib.Close()
	view, err := lib.Prepare(context.Background())
	if err != nil || view.Kit.State != "downloading" || view.Kit.Path != root || view.Kit.Name == "" {
		t.Fatalf("kit %+v err %v", view.Kit, err)
	}
	close(block)
	waitUntil(t, func() bool {
		got, _ := lib.Status(context.Background(), false)
		return got.Kit.State == "ready" || got.Kit.State == "failed"
	})
}

func TestParseStatusDropsUnknownEnums(t *testing.T) {
	raw := []byte(`{
		"schema":"localmodels.library-status/v1",
		"tool_version":"0.1.0-dev.111",
		"host":{"platform":"windows","arch":"amd64","gpus":[{"index":0,"name":"RTX","total_bytes":8000}]},
		"models":[
			{"id":"a:Q4","name":"A","engine":"polystrata","offload_mode":"hybrid_gpu_ram","state":"idle","engine_display_name":"PolyStrata"},
			{"id":"b:Q4","name":"B","engine":"future","offload_mode":"tape","state":"absent","engine_display_name":"Later"}
		]
	}`)
	version, host, models, _, err := ParseStatus(raw)
	if err != nil {
		t.Fatal(err)
	}
	if version != "0.1.0-dev.111" || host.Arch != "x86_64" || host.GPUs[0].Name != "RTX" {
		t.Fatalf("host %+v %s", host, version)
	}
	if models[0].Engine != "polystrata" || models[0].OffloadMode != "hybrid_gpu_ram" || models[0].EngineDisplayName != "PolyStrata" {
		t.Fatalf("kept %+v", models[0])
	}
	if models[1].Engine != "" || models[1].OffloadMode != "" || models[1].EngineDisplayName != "" {
		t.Fatalf("dropped %+v", models[1])
	}
	if _, _, _, _, err := ParseStatus([]byte(`{"schema":"nope","host":{}}`)); err == nil {
		t.Fatal("bad schema should fail")
	}
}

func TestLoadProbesThenBecomesReady(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	status := statusJSON(srv.URL+"/v1", "loaded")
	runner := scriptRunner{fn: func(args []string) (int, string) {
		if contains(args, "status") {
			return 0, status
		}
		return 0, `{"event":"progress","phase":"load","completed":1,"total":2}`
	}}
	lib := OpenWith(t.TempDir(), runner, func(context.Context) (localkit.Tool, error) {
		return localkit.Tool{Python: "python", ModuleDir: t.TempDir()}, nil
	})
	lib.tool = localkit.Tool{Python: "python", ModuleDir: t.TempDir()}
	defer lib.Close()
	var ready []Ready
	lib.OnChange(func(_ View, got []Ready) { ready = got })
	if _, err := lib.Load(context.Background(), "m:Q4", false); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return len(ready) == 1 && ready[0].ServedModel == "served" })
	if ready[0].BaseURL != strings.TrimRight(srv.URL+"/v1", "/") || ready[0].APIKey != "sk-local" {
		t.Fatalf("ready %+v", ready[0])
	}
	if Window("served") != 0 {
		t.Fatal("window is registered by the app, not the library")
	}
}

func TestLoadHealthFailureStaysOutOfReady(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	runner := scriptRunner{fn: func(args []string) (int, string) {
		if contains(args, "status") {
			return 0, statusJSON(srv.URL+"/v1", "loaded")
		}
		return 0, ""
	}}
	lib := OpenWith(t.TempDir(), runner, nil)
	lib.tool = localkit.Tool{Python: "python", ModuleDir: t.TempDir()}
	defer lib.Close()
	if _, err := lib.Load(context.Background(), "m:Q4", true); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		view, _ := lib.Status(context.Background(), false)
		for _, model := range view.Models {
			if model.ErrorCode == CodeHealthFailed {
				return true
			}
		}
		return false
	})
	view, _ := lib.Status(context.Background(), false)
	if len(lib.readyFrom(view)) != 0 {
		t.Fatal("unhealthy model became ready")
	}
}

func TestLoadStaysStartingUntilStatusCatchesUp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	var statusN int
	runner := scriptRunner{fn: func(args []string) (int, string) {
		if contains(args, "status") {
			statusN++
			if statusN < 3 {
				return 0, statusJSON(srv.URL+"/v1", "idle")
			}
			return 0, statusJSON(srv.URL+"/v1", "loaded")
		}
		return 0, ""
	}}
	lib := OpenWith(t.TempDir(), runner, nil)
	lib.tool = localkit.Tool{Python: "python", ModuleDir: t.TempDir()}
	defer lib.Close()
	var mu sync.Mutex
	var states []string
	lib.OnChange(func(view View, _ []Ready) {
		for _, model := range view.Models {
			if model.ID != "m:Q4" {
				continue
			}
			mu.Lock()
			states = append(states, model.State)
			mu.Unlock()
		}
	})
	if _, err := lib.Load(context.Background(), "m:Q4", false); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, state := range states {
			if state == "loaded" {
				return true
			}
		}
		return false
	})
	mu.Lock()
	defer mu.Unlock()
	for _, state := range states {
		if state == "idle" {
			t.Fatalf("starting fell back to idle: %v", states)
		}
	}
}

func TestCloseUnloadsRunningServersOnce(t *testing.T) {
	var n int
	lib := OpenWith(t.TempDir(), scriptRunner{fn: func(args []string) (int, string) {
		if contains(args, "--all") {
			n++
		}
		return 0, ""
	}}, nil)
	lib.tool = localkit.Tool{Python: "python", ModuleDir: t.TempDir()}
	lib.Close()
	lib.Close()
	if n != 1 {
		t.Fatalf("unload --all ran %d times", n)
	}
}

func TestExplainRoomSaysWhichMemoryIsShort(t *testing.T) {
	ram := explainRoom("spark needs 10364125184 bytes of system memory, exceeding 8050290688 bytes available", false)
	if !strings.Contains(ram, "内存") || strings.Contains(ram, "先停掉") {
		t.Fatal(ram)
	}
	gpu := explainRoom("m needs 12000000000 bytes of GPU memory, exceeding 4000000000 bytes available", false)
	if !strings.Contains(gpu, "显存") || strings.Contains(gpu, "先停掉") {
		t.Fatal(gpu)
	}
	busy := explainRoom("m needs 12000000000 bytes of GPU memory, exceeding 4000000000 bytes available", true)
	if !strings.Contains(busy, "先停掉") {
		t.Fatal(busy)
	}
}

func TestReapIgnoresUnrelatedProcess(t *testing.T) {
	dir := t.TempDir()
	dep := filepath.Join(dir, "spark")
	if err := os.MkdirAll(dep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dep, "server.pid"), []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}
	reapDeployments(dir)
	if os.Getpid() <= 1 {
		t.Fatal("pid")
	}
	if !engineProcess("llama-server.exe") || !engineProcess(`C:\engines\llama-server`) || engineProcess("python.exe") || engineProcess("yoyo.exe") {
		t.Fatal("engine name rule")
	}
}

type scriptRunner struct {
	fn func(args []string) (int, string)
}

func (s scriptRunner) Run(ctx context.Context, cmd Command, onLine func(string)) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	code, out := s.fn(cmd.Args)
	for _, line := range strings.Split(out, "\n") {
		if line != "" && onLine != nil {
			onLine(line)
		}
	}
	return code, nil
}

func TestFailedOverlayLeavesTheDiskState(t *testing.T) {
	lib := Open(t.TempDir())
	defer lib.Close()
	lib.mu.Lock()
	lib.view.Models = []Model{
		{ID: "idle", Name: "Idle", State: "idle"},
		{ID: "loaded", Name: "Loaded", State: "loaded"},
		{ID: "stale", Name: "Stale", State: "loaded"},
	}
	lib.overlays["idle"] = overlay{state: "failed", code: "LOAD_NO_ROOM", detail: "需要内存"}
	lib.overlays["loaded"] = overlay{state: "failed", code: CodeHealthFailed, detail: "no answer"}
	lib.overlays["stale"] = overlay{state: "failed", code: "LOAD_NO_ROOM", detail: "old"}
	lib.mu.Unlock()

	view := lib.snapshot()
	got := map[string]Model{}
	for _, model := range view.Models {
		got[model.ID] = model
	}
	if got["idle"].State != "idle" || got["idle"].ErrorCode != "LOAD_NO_ROOM" || got["idle"].ErrorDetail != "需要内存" {
		t.Fatalf("idle %+v", got["idle"])
	}
	if got["loaded"].State != "failed" || got["loaded"].ErrorCode != CodeHealthFailed {
		t.Fatalf("loaded %+v", got["loaded"])
	}
	if got["stale"].State != "loaded" || got["stale"].ErrorCode != "" {
		t.Fatalf("stale %+v", got["stale"])
	}
	if len(lib.readyFrom(view)) != 0 {
		t.Fatal("a health failure stayed selectable")
	}
}

func statusJSON(base, state string) string {
	return `{
		"schema":"localmodels.library-status/v1",
		"tool_version":"test",
		"host":{"platform":"linux","arch":"amd64"},
		"models":[{
			"id":"m:Q4","name":"M","state":"` + state + `","engine":"llama.cpp",
			"context_tokens":65536,
			"endpoint":{"base_url":"` + base + `","gateway_model":"served","api_key":"sk-local"}
		}]
	}`
}

func contains(args []string, needle string) bool {
	for _, arg := range args {
		if arg == needle {
			return true
		}
	}
	return false
}

func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out")
}
