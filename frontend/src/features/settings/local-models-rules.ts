/**
 * 拥有：本地模型页怎么读工具包给出的「不可用原因」。哪些模型被整台电脑拦住，以及一条原因对应哪一句文案。
 * 不拥有：文案文字和界面。这里不调用 api。
 */

/** UnavailableReason 是工具包说一颗模型在这台电脑上下载不了的原因。字段和后端 localmodels.Unavailable 一致。 */
export type UnavailableReason = {
  code: string;
  gpu_vendor?: string;
  memory_kind?: string;
  need_bytes?: number;
  have_bytes?: number;
  required_cuda?: string;
  detected_cuda?: string;
  driver_version?: string;
  missing_libraries?: string[];
  required_glibc?: string;
  detected_glibc?: string;
};

/** RuleModel 是这里读到的模型字段。downloadable 缺失表示工具包没有给出判断，按可以下载处理。 */
export type RuleModel = {
  state: string;
  downloadable?: boolean;
  unavailable?: UnavailableReason;
};

/** HOST_BLOCKERS 是整台电脑层面的原因，按提示的优先级排列：先让用户更新驱动，再补系统库，最后才是显卡不受支持。 */
const HOST_BLOCKERS = ["DRIVER_UPDATE_REQUIRED", "RUNTIME_DEPENDENCY_MISSING", "GPU_UNSUPPORTED"] as const;

export type HostBlockerCode = (typeof HOST_BLOCKERS)[number];

/** HostBlocker 是一条整机原因，code 一定在 HOST_BLOCKERS 里。 */
export type HostBlocker = UnavailableReason & { code: HostBlockerCode };

/** isBlocked 为真表示这颗模型还没下载，并且工具包明确说下载不了。已经在盘上的模型不受影响。 */
export function isBlocked(model: RuleModel): boolean {
  return model.state === "absent" && model.downloadable === false;
}

/** DOWNLOAD_STOPPED 是下载没完成的失败码。这种模型还不在这台电脑上，重试是再下载，不算「我的模型」。 */
const DOWNLOAD_STOPPED = new Set(["DOWNLOAD_FAILED", "NETWORK_UNAVAILABLE", "DISK_INSUFFICIENT", "CHECKSUM_MISMATCH", "MODEL_FILES_MISSING"]);

/** ModelFaceInput 是画状态、分类和按钮时读到的字段。 */
export type ModelFaceInput = RuleModel & { fits_now?: boolean; error_code?: string };

/** ModelStatus 是卡片上那一个状态点。tight 是已经下载但现在放不下。unavailable 是这台电脑下载不了。 */
export type ModelStatus = "loaded" | "loading" | "downloading" | "idle" | "tight" | "failed" | "absent" | "unavailable";

/** ModelAction 是卡片上的一个操作。 */
export type ModelAction = "download" | "load" | "unload";

/**
 * ModelFace 是一张模型卡片该怎么画。
 * status 是状态点。mine 为真时出现在「我的模型」。
 * primary 是主按钮，没有时不画。retry 是失败后的重试，跟着失败种类走下载或启动。
 * remove 为真时可以删除权重。stop 为真时可以停止，健康检查失败时进程可能还在。
 * cancel 为真时下载或启动还在进行。
 */
export type ModelFace = {
  status: ModelStatus;
  mine: boolean;
  primary?: ModelAction;
  retry?: "download" | "load";
  remove: boolean;
  stop: boolean;
  cancel: boolean;
};

/** modelFace 从工具包的状态算出状态点、归类和按钮。同一状态在聊天模型和语音模型上用同一套。 */
export function modelFace(model: ModelFaceInput): ModelFace {
  const code = model.error_code || "";
  const downloadStopped = model.state === "failed" && DOWNLOAD_STOPPED.has(code);
  const healthFailed = model.state === "failed" && code === "HEALTH_CHECK_FAILED";
  let status: ModelStatus = "absent";
  switch (model.state) {
    case "loaded":
    case "loading":
    case "downloading":
    case "idle":
    case "failed":
      status = model.state;
      break;
    default:
      status = model.downloadable === false ? "unavailable" : "absent";
  }
  if (status === "idle" && model.fits_now === false) status = "tight";
  const onDisk = model.state === "loaded" || model.state === "loading" || model.state === "idle" || model.state === "downloading";
  const mine = onDisk || (model.state === "failed" && !downloadStopped);
  const working = model.state === "loading" || model.state === "downloading";
  let primary: ModelAction | undefined;
  if (model.state === "absent" || model.state === "") primary = "download";
  else if (model.state === "idle") primary = "load";
  else if (model.state === "loaded") primary = "unload";
  const face: ModelFace = {
    status,
    mine,
    remove: model.state === "idle" || (model.state === "failed" && !downloadStopped && !healthFailed),
    stop: model.state === "loaded" || healthFailed,
    cancel: working,
  };
  if (primary) face.primary = primary;
  if (model.state === "failed") face.retry = downloadStopped ? "download" : "load";
  return face;
}

/**
 * hostBlocker 在每一颗模型都被拦住、并且原因里有整机层面的一条时返回它，否则返回 null。
 * 只要有一颗模型能下载或已经在用，就不是整机问题，各颗模型自己说明原因。
 */
export function hostBlocker(models: RuleModel[]): HostBlocker | null {
  if (models.length === 0 || !models.every(isBlocked)) return null;
  for (const code of HOST_BLOCKERS) {
    const hit = models.find((model) => model.unavailable?.code === code)?.unavailable;
    if (hit) return { ...hit, code };
  }
  return null;
}

/** Described 是一条原因对应的文案键和要填进去的值。键指向 copy 里 localModels.unavailable。 */
export type Described = { key: string; vars: Record<string, string> };

/** describeUnavailable 把一条原因翻成文案键。bytes 把字节数格式化成界面上的写法。 */
export function describeUnavailable(reason: UnavailableReason, bytes: (n: number) => string): Described {
  const need = reason.need_bytes ? bytes(reason.need_bytes) : "";
  const have = reason.have_bytes !== undefined ? bytes(reason.have_bytes) || "0 B" : "";
  switch (reason.code) {
    case "GPU_UNSUPPORTED":
      return { key: reason.gpu_vendor === "amd" ? "gpuAmd" : reason.gpu_vendor === "intel" ? "gpuIntel" : reason.gpu_vendor === "none" ? "gpuNone" : "gpuUnknown", vars: {} };
    case "DRIVER_UPDATE_REQUIRED":
      if (reason.required_cuda && reason.detected_cuda) {
        return { key: "driverVersions", vars: { required: reason.required_cuda, detected: reason.detected_cuda } };
      }
      if (reason.required_cuda) return { key: "driverRequired", vars: { required: reason.required_cuda } };
      return { key: "driverUnknown", vars: {} };
    case "RUNTIME_DEPENDENCY_MISSING":
      if (reason.missing_libraries?.length) return { key: "runtimeLibraries", vars: { libraries: reason.missing_libraries.join(", ") } };
      if (reason.required_glibc && reason.detected_glibc) {
        return { key: "runtimeGlibc", vars: { required: reason.required_glibc, detected: reason.detected_glibc } };
      }
      return { key: "runtimeGeneric", vars: {} };
    case "MEMORY_INSUFFICIENT":
      return need && have ? { key: "memorySizes", vars: { need, have } } : { key: "memory", vars: {} };
    case "DISK_INSUFFICIENT":
      return need && have ? { key: "diskSizes", vars: { need, have } } : { key: "disk", vars: {} };
    case "PLATFORM_UNSUPPORTED":
      return { key: "platform", vars: {} };
    default:
      return { key: "generic", vars: {} };
  }
}

/** KitPhase 是推理引擎这一块同时只显示一种的状态。checking 只在第一次拿到快照之前。 */
export type KitPhase = "checking" | "missing" | "downloading" | "ready" | "failed";

/**
 * kitPhase 把服务端状态收成界面上的一种。
 * hold 为真表示这次更新还没结束。服务端短暂回到 ready 时不能把“正在更新”盖掉，否则更新按钮会闪。
 */
export function kitPhase(server: string | undefined, hasView: boolean, hold: boolean): KitPhase {
  if (!hasView) return "checking";
  if (hold) return "downloading";
  if (server === "ready" || server === "downloading" || server === "failed") return server;
  return "missing";
}

/** EngineButton 是引擎标题旁的那一个按钮。同一时刻只有一个，没有时不画。 */
export type EngineButton = "" | "prepare" | "retry" | "update";

/** engineButton 决定画准备、重试还是更新。更新进行中、已经就绪且不是旧版本时，不画按钮。已经装过但没换成新版本时仍是更新，不是第一次准备。 */
export function engineButton(phase: KitPhase, outdated: boolean): EngineButton {
  if (phase === "failed" && outdated) return "update";
  if (phase === "failed") return "retry";
  if (phase === "missing") return "prepare";
  if (phase === "ready" && outdated) return "update";
  return "";
}

/** fillVars 把文案里的 {name} 换成对应的值。没有给出的占位符保持原样，方便一眼看出缺了什么。 */
export function fillVars(template: string, vars: Record<string, string>): string {
  return template.replace(/\{(\w+)\}/g, (whole, name: string) => vars[name] ?? whole);
}
