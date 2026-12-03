/**
 * 拥有：第一次启动、还没有任何对话服务商时弹出的配置引导：挑厂商、粘贴 key、保存并测一次连接。
 * 不拥有：服务商的完整编辑（地址、模型目录、删除），那些在设置页。是否弹出由调用方按 health 决定。
 */
import { useState } from "react";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../components/ui/dialog";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { useCopy } from "../../lib/i18n";
import * as api from "../../lib/client";
import { toast } from "../../lib/toast";
import { cn } from "../../lib/utils";
import { PROVIDER_PRESETS, providerPreset } from "../../lib/providers";
import type { ChatProvider } from "../../lib/protocol";
import { ProviderMark } from "./ProviderMark";
import { CONTROL_LG } from "./SettingChrome";

const DISMISS_KEY = "yoyo.provider-onboard-dismissed";

/** 引导里直接列出的厂商：不需要网关或自填地址的预设。其余的去设置页。 */
const QUICK_PRESETS = PROVIDER_PRESETS.filter((p) => p.id !== "custom" && !p.hint);

/** providerOnboardDismissed 读出用户是否点过「以后再说」。存储不可用时按没点过算。 */
export function providerOnboardDismissed(): boolean {
  try {
    return localStorage.getItem(DISMISS_KEY) === "1";
  } catch {
    return false;
  }
}

/** dismissProviderOnboard 记下「以后再说」，之后启动不再弹。写不进去时下次还会弹，不影响使用。 */
export function dismissProviderOnboard() {
  try {
    localStorage.setItem(DISMISS_KEY, "1");
  } catch {
    /* 写不进去就算了。 */
  }
}

/**
 * ProviderOnboarding 让新用户在一个小窗里接上第一家服务商。
 * open 控制开关。onLater 在关掉或点「以后再说」时调用。onConnected 在保存并测通之后调用。onMore 打开设置页的服务商标签。
 */
export function ProviderOnboarding(props: {
  open: boolean;
  onLater: () => void;
  onConnected: () => void | Promise<void>;
  onMore: () => void;
}) {
  const copy = useCopy();
  const t = copy.settings;
  const [vendor, setVendor] = useState(QUICK_PRESETS[0]?.id || "openai");
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  /** 已经保存过的那一条。测试失败后再点一次时更新它，不再新建一条。 */
  const [savedId, setSavedId] = useState("");
  const preset = providerPreset(vendor);
  const canSubmit = !busy && !!preset && (!!key.trim() || !!savedId);

  /** 保存当前选的厂商并测一次连接。通了就交给调用方收尾。 */
  async function submit() {
    if (!preset || !canSubmit) return;
    setBusy(true);
    setError("");
    try {
      const models = preset.models.includes(preset.model) ? preset.models : [preset.model, ...preset.models];
      /** 全新安装会预置一条没有密钥的连接。同厂商有这样一条时直接更新它，不在旁边再建一条重复的。 */
      let targetId = savedId;
      if (!targetId) {
        const rows = await api.listChatProviders().catch(() => [] as ChatProvider[]);
        targetId = rows.find((p) => p.vendor === preset.id && !p.hasKey)?.id || "";
      }
      const out = await api.upsertChatProvider(
        {
          id: targetId || undefined,
          name: preset.label,
          vendor: preset.id,
          endpoint: preset.baseUrl,
          model: preset.model,
          models,
          make_default: true,
          active: true,
        },
        key.trim(),
      );
      setSavedId(out.id);
      const r = await api.testProvider(out.id);
      if (r?.ok) {
        toast.success(t.testOk);
        await props.onConnected();
      } else {
        setError(String(r?.error || t.testFail));
      }
    } catch (e) {
      setError(api.errMessage(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog open={props.open} onOpenChange={(open) => { if (!open && !busy) props.onLater(); }}>
      <DialogContent
        className="no-drag h-auto max-h-[min(640px,calc(100dvh-3rem))] w-[min(520px,calc(100%-3rem))] gap-4 overflow-y-auto p-6"
        data-testid="provider-onboarding"
      >
        <div>
          <DialogTitle className="text-ui-title-s font-medium text-foreground">{t.onboardTitle}</DialogTitle>
          <DialogDescription className="mt-1 text-ui-body leading-[1.5] text-muted">{t.onboardLead}</DialogDescription>
        </div>

        <div className="grid grid-cols-2 gap-1 sm:grid-cols-3" role="group" aria-label={t.pickVendor}>
          {QUICK_PRESETS.map((p) => (
            <button
              type="button"
              key={p.id}
              aria-pressed={p.id === vendor}
              disabled={busy}
              onClick={() => { setVendor(p.id); setError(""); }}
              className={cn(
                "flex items-center gap-2 rounded-md px-2 py-2 text-left transition-colors hover:bg-lift/70",
                p.id === vendor && "bg-lift",
              )}
            >
              <ProviderMark id={p.id} className="size-7" />
              <span className="min-w-0 truncate text-ui-body font-medium text-foreground">{p.label}</span>
            </button>
          ))}
        </div>

        <label className="flex flex-col gap-[var(--space-item)] text-ui-body-l leading-[1.45] text-foreground">
          {t.apiKey}
          <Input
            type="password"
            autoComplete="off"
            spellCheck={false}
            autoFocus
            className={CONTROL_LG}
            placeholder={savedId ? t.keepKey : t.apiKeyPh}
            value={key}
            disabled={busy}
            onChange={(e) => { setKey(e.target.value); setError(""); }}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                void submit();
              }
            }}
          />
        </label>

        {error ? <p role="alert" className="text-ui-body leading-[1.5] text-danger">{t.onboardFailed} {error}</p> : null}

        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" variant="ghost" disabled={busy} onClick={props.onMore}>{t.onboardMore}</Button>
          <span className="flex-1" />
          <Button size="sm" variant="ghost" disabled={busy} onClick={props.onLater}>{t.onboardLater}</Button>
          <Button size="sm" disabled={!canSubmit} onClick={() => void submit()}>
            {busy ? t.onboardTesting : t.onboardConnect}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}
