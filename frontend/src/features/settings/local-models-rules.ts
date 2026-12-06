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

/** fillVars 把文案里的 {name} 换成对应的值。没有给出的占位符保持原样，方便一眼看出缺了什么。 */
export function fillVars(template: string, vars: Record<string, string>): string {
  return template.replace(/\{(\w+)\}/g, (whole, name: string) => vars[name] ?? whole);
}
