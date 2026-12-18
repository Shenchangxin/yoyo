// 锁住本地模型页对「不可用原因」的读法：整机拦截的判定和优先级，以及每条原因对应的文案键。
import { test } from "node:test";
import assert from "node:assert/strict";
import { describeUnavailable, engineButton, fillVars, hostBlocker, isBlocked, kitPhase, modelFace, type RuleModel } from "./local-models-rules.ts";

const bytes = (n: number) => `${Math.round(n / (1 << 30))} GB`;

function blocked(code: string, extra: Record<string, unknown> = {}): RuleModel {
  return { state: "absent", downloadable: false, unavailable: { code, ...extra } };
}

test("a model is blocked only when it is not on disk and the kit said it cannot be downloaded", () => {
  assert.equal(isBlocked(blocked("GPU_UNSUPPORTED")), true);
  assert.equal(isBlocked({ state: "absent", downloadable: true }), false);
  assert.equal(isBlocked({ state: "absent" }), false, "no verdict from the kit means downloadable");
  assert.equal(isBlocked({ state: "idle", downloadable: false }), false, "a model already on disk is never blocked");
});

test("every model blocked by an unsupported GPU raises one host blocker", () => {
  const found = hostBlocker([blocked("GPU_UNSUPPORTED", { gpu_vendor: "intel" }), blocked("GPU_UNSUPPORTED", { gpu_vendor: "intel" })]);
  assert.equal(found?.code, "GPU_UNSUPPORTED");
  assert.equal(found?.gpu_vendor, "intel");
});

test("one downloadable or active model means the problem is not the whole computer", () => {
  assert.equal(hostBlocker([blocked("GPU_UNSUPPORTED"), { state: "absent", downloadable: true }]), null);
  assert.equal(hostBlocker([blocked("GPU_UNSUPPORTED"), { state: "loaded" }]), null);
  assert.equal(hostBlocker([]), null);
});

test("memory and disk shortfalls are per model, never a host blocker", () => {
  assert.equal(hostBlocker([blocked("MEMORY_INSUFFICIENT"), blocked("DISK_INSUFFICIENT")]), null);
});

test("the driver is reported before a missing library, and a missing library before the GPU", () => {
  const driver = hostBlocker([blocked("GPU_UNSUPPORTED"), blocked("RUNTIME_DEPENDENCY_MISSING"), blocked("DRIVER_UPDATE_REQUIRED")]);
  assert.equal(driver?.code, "DRIVER_UPDATE_REQUIRED");
  const runtime = hostBlocker([blocked("GPU_UNSUPPORTED"), blocked("RUNTIME_DEPENDENCY_MISSING")]);
  assert.equal(runtime?.code, "RUNTIME_DEPENDENCY_MISSING");
});

test("each GPU vendor gets its own sentence", () => {
  const key = (vendor?: string) => describeUnavailable({ code: "GPU_UNSUPPORTED", gpu_vendor: vendor }, bytes).key;
  assert.equal(key("intel"), "gpuIntel");
  assert.equal(key("amd"), "gpuAmd");
  assert.equal(key("none"), "gpuNone");
  assert.equal(key(), "gpuUnknown");
});

test("driver reasons carry the CUDA versions the kit measured", () => {
  const both = describeUnavailable({ code: "DRIVER_UPDATE_REQUIRED", required_cuda: "13.0", detected_cuda: "12.8" }, bytes);
  assert.deepEqual(both, { key: "driverVersions", vars: { required: "13.0", detected: "12.8" } });
  assert.equal(describeUnavailable({ code: "DRIVER_UPDATE_REQUIRED", required_cuda: "13.0" }, bytes).key, "driverRequired");
  assert.equal(describeUnavailable({ code: "DRIVER_UPDATE_REQUIRED" }, bytes).key, "driverUnknown");
});

test("memory and disk reasons show sizes only when both numbers are known", () => {
  const GB = 2 ** 30;
  const sized = describeUnavailable({ code: "MEMORY_INSUFFICIENT", need_bytes: 8 * GB, have_bytes: 4 * GB }, bytes);
  assert.deepEqual(sized, { key: "memorySizes", vars: { need: "8 GB", have: "4 GB" } });
  assert.equal(describeUnavailable({ code: "MEMORY_INSUFFICIENT" }, bytes).key, "memory");
  assert.equal(describeUnavailable({ code: "DISK_INSUFFICIENT", need_bytes: 8 * GB, have_bytes: 0 }, bytes).key, "diskSizes");
});

test("runtime reasons name the missing libraries, then glibc, then fall back", () => {
  const libs = describeUnavailable({ code: "RUNTIME_DEPENDENCY_MISSING", missing_libraries: ["libgomp1", "libvulkan1"] }, bytes);
  assert.deepEqual(libs, { key: "runtimeLibraries", vars: { libraries: "libgomp1, libvulkan1" } });
  assert.equal(describeUnavailable({ code: "RUNTIME_DEPENDENCY_MISSING", required_glibc: "2.31", detected_glibc: "2.27" }, bytes).key, "runtimeGlibc");
  assert.equal(describeUnavailable({ code: "RUNTIME_DEPENDENCY_MISSING" }, bytes).key, "runtimeGeneric");
  assert.equal(describeUnavailable({ code: "UNAVAILABLE" }, bytes).key, "generic");
});

test("fillVars keeps a placeholder that has no value", () => {
  assert.equal(fillVars("CUDA {detected} < {required}", { required: "13.0" }), "CUDA {detected} < 13.0");
});

test("status, mine, and buttons follow the kit state", () => {
  assert.deepEqual(modelFace({ state: "loaded" }), { status: "loaded", mine: true, primary: "unload", remove: false, stop: true, cancel: false });
  assert.deepEqual(modelFace({ state: "idle", fits_now: true }), { status: "idle", mine: true, primary: "load", remove: true, stop: false, cancel: false });
  assert.equal(modelFace({ state: "idle", fits_now: false }).status, "tight");
  assert.equal(modelFace({ state: "idle", fits_now: false }).primary, "load");
  assert.equal(modelFace({ state: "absent", downloadable: false }).status, "unavailable");
  assert.equal(modelFace({ state: "absent", downloadable: false }).mine, false);
  assert.equal(modelFace({ state: "absent" }).primary, "download");
  const stopped = modelFace({ state: "failed", error_code: "DOWNLOAD_FAILED" });
  assert.equal(stopped.mine, false);
  assert.equal(stopped.retry, "download");
  assert.equal(stopped.remove, false);
  const health = modelFace({ state: "failed", error_code: "HEALTH_CHECK_FAILED" });
  assert.equal(health.mine, true);
  assert.equal(health.retry, "load");
  assert.equal(health.stop, true);
  assert.equal(health.remove, false);
  assert.equal(modelFace({ state: "failed", error_code: "LOAD_NO_ROOM" }).retry, "load");
  assert.equal(modelFace({ state: "loading" }).cancel, true);
  assert.equal(modelFace({ state: "loading" }).primary, undefined);
});

test("an update keeps one phase and one button until it finishes", () => {
  assert.equal(kitPhase("ready", true, true), "downloading");
  assert.equal(engineButton("downloading", true), "");
  assert.equal(engineButton(kitPhase("ready", true, false), true), "update");
  assert.equal(engineButton("failed", true), "update");
  assert.equal(engineButton("failed", false), "retry");
  assert.equal(engineButton("missing", false), "prepare");
  assert.equal(engineButton("ready", false), "");
  assert.equal(engineButton("checking", true), "");
});
