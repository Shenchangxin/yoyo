/**
 * 拥有：OpenAI 兼容聊天供应商的预设地址和默认模型，与 Open-Vetta 的目录对齐；国内厂商用国内端点。
 * 不拥有：密钥、连接探测，以及当前会话实际选用的供应商。
 */

/** ProviderRegion 预设面向的地区。国内厂商的 key 和国际站不通用，所以端点按地区分开。 */
export type ProviderRegion = "cn" | "global";

/** ProviderPreset 一条预设。hint 只在需要网关或自行填写端点时出现。 */
export type ProviderPreset = {
  id: string;
  label: string;
  region: ProviderRegion;
  baseUrl: string;
  model: string;
  models: string[];
  hint?: string;
};

/** PROVIDER_PRESETS 可一键套用的供应商预设。custom 没有基址，套用时要跳过。 */
export const PROVIDER_PRESETS: ProviderPreset[] = [
  {
    id: "deepseek",
    label: "DeepSeek",
    region: "cn",
    baseUrl: "https://api.deepseek.com",
    model: "deepseek-chat",
    models: ["deepseek-chat", "deepseek-reasoner"],
  },
  {
    id: "moonshot",
    label: "Kimi 月之暗面",
    region: "cn",
    baseUrl: "https://api.moonshot.cn/v1",
    model: "kimi-k2-0905-preview",
    models: ["kimi-k2-0905-preview", "kimi-k2-turbo-preview", "moonshot-v1-auto"],
  },
  {
    id: "dashscope",
    label: "通义千问 百炼",
    region: "cn",
    baseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1",
    model: "qwen-plus",
    models: ["qwen-plus", "qwen-max", "qwen-turbo", "qwq-plus"],
  },
  {
    id: "zhipu",
    label: "智谱 GLM",
    region: "cn",
    baseUrl: "https://open.bigmodel.cn/api/paas/v4",
    model: "glm-4.5",
    models: ["glm-4.5", "glm-4.5-air", "glm-4-flash"],
  },
  {
    id: "doubao",
    label: "豆包 火山方舟",
    region: "cn",
    baseUrl: "https://ark.cn-beijing.volces.com/api/v3",
    model: "doubao-seed-1-6-250615",
    models: ["doubao-seed-1-6-250615", "doubao-seed-1-6-flash-250615", "doubao-1-5-pro-32k-250115"],
  },
  {
    id: "minimax",
    label: "MiniMax",
    region: "cn",
    baseUrl: "https://api.minimaxi.com/v1",
    model: "MiniMax-M2",
    models: ["MiniMax-M2"],
  },
  {
    id: "hunyuan",
    label: "腾讯混元",
    region: "cn",
    baseUrl: "https://api.hunyuan.cloud.tencent.com/v1",
    model: "hunyuan-turbos-latest",
    models: ["hunyuan-turbos-latest", "hunyuan-t1-latest", "hunyuan-lite"],
  },
  {
    id: "spark",
    label: "讯飞星火",
    region: "cn",
    baseUrl: "https://spark-api-open.xf-yun.com/v1",
    model: "4.0Ultra",
    models: ["4.0Ultra", "generalv3.5", "lite"],
  },
  {
    id: "siliconflow",
    label: "硅基流动",
    region: "cn",
    baseUrl: "https://api.siliconflow.cn/v1",
    model: "deepseek-ai/DeepSeek-V3",
    models: ["deepseek-ai/DeepSeek-V3", "deepseek-ai/DeepSeek-R1", "Qwen/Qwen2.5-72B-Instruct"],
  },
  {
    id: "openai",
    label: "OpenAI",
    region: "global",
    baseUrl: "https://api.openai.com/v1",
    model: "gpt-4.1-mini",
    models: ["gpt-4.1", "gpt-4.1-mini", "o4-mini"],
  },
  {
    id: "claude",
    label: "Claude",
    region: "global",
    baseUrl: "https://api.anthropic.com/v1",
    model: "claude-sonnet-4-5",
    models: ["claude-sonnet-4-5", "claude-opus-4-1"],
    hint: "Needs an OpenAI-compatible gateway, or use OpenRouter.",
  },
  {
    id: "gemini",
    label: "Gemini",
    region: "global",
    baseUrl: "https://generativelanguage.googleapis.com/v1beta/openai",
    model: "gemini-2.5-flash",
    models: ["gemini-2.5-pro", "gemini-2.5-flash"],
  },
  {
    id: "kimi",
    label: "Kimi (Global)",
    region: "global",
    baseUrl: "https://api.moonshot.ai/v1",
    model: "kimi-k2-0905",
    models: ["kimi-k2-0905", "moonshot-v1-auto"],
  },
  {
    id: "qwen",
    label: "Qwen (Global)",
    region: "global",
    baseUrl: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1",
    model: "qwen-plus",
    models: ["qwen-plus", "qwen-max", "qwq-plus"],
  },
  {
    id: "zai",
    label: "Z.ai (GLM)",
    region: "global",
    baseUrl: "https://api.z.ai/api/paas/v4",
    model: "glm-4.5",
    models: ["glm-4.5", "glm-4.5-air"],
  },
  {
    id: "grok",
    label: "Grok",
    region: "global",
    baseUrl: "https://api.x.ai/v1",
    model: "grok-4",
    models: ["grok-4", "grok-3"],
  },
  {
    id: "groq",
    label: "Groq",
    region: "global",
    baseUrl: "https://api.groq.com/openai/v1",
    model: "llama-3.3-70b-versatile",
    models: ["llama-3.3-70b-versatile", "openai/gpt-oss-120b"],
  },
  {
    id: "openrouter",
    label: "OpenRouter",
    region: "global",
    baseUrl: "https://openrouter.ai/api/v1",
    model: "anthropic/claude-sonnet-4.5",
    models: ["anthropic/claude-sonnet-4.5", "openai/gpt-4.1", "google/gemini-2.5-flash"],
  },
  {
    id: "azure",
    label: "Azure OpenAI",
    region: "global",
    baseUrl: "https://YOUR_RESOURCE.openai.azure.com/openai/v1",
    model: "gpt-4.1-mini",
    models: ["gpt-4.1", "gpt-4.1-mini"],
    hint: "Replace YOUR_RESOURCE with the Azure resource name.",
  },
  {
    id: "custom",
    label: "Custom",
    region: "global",
    baseUrl: "",
    model: "",
    models: [],
    hint: "Any OpenAI-compatible /v1/chat/completions endpoint.",
  },
];

/** providerPreset 按 id 查找预设。 */
export function providerPreset(id: string): ProviderPreset | undefined {
  return PROVIDER_PRESETS.find((p) => p.id === id);
}

/** applyProviderPreset 取出基址、默认模型和模型列表。custom 与未知 id 没有可套用的地址，返回空。 */
export function applyProviderPreset(id: string): Pick<ProviderPreset, "baseUrl" | "model" | "models"> | null {
  const p = providerPreset(id);
  if (!p || p.id === "custom") return null;
  return { baseUrl: p.baseUrl, model: p.model, models: p.models };
}
