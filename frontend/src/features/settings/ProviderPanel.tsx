/**
 * 拥有：对话服务商和模型目录的编辑。
 * 不拥有：生成服务。保存、探测和设默认会调用 api 改状态。
 */
import { useEffect, useMemo, useRef, useState } from "react";
import { AnimatePresence, motion } from "motion/react";
import { toast } from "../../lib/toast";
import { Check, ChevronDown, Plus, RefreshCw, X } from "lucide-react";
import { useCopy } from "../../lib/i18n";
import * as api from "../../lib/client";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { Switch } from "../../components/ui/switch";
import { cn } from "../../lib/utils";
import { applyProviderPreset, PROVIDER_PRESETS, providerPreset } from "../../lib/providers";
import { formatTokens, mergeModelIds, modelsForProvider, type ModelsDevCatalog } from "../../lib/models-dev";
import { useModelCatalog } from "../../lib/model-catalog";
import type { ChatProvider } from "../../lib/protocol";
import { ConfirmDialog } from "../ConfirmDialog";
import { DURATION, motionTransition, useMotionReduced } from "../../lib/motion";
import {
  CONTROL_LG,
  SettingRow,
  SettingSection,
  SettingsSaveBar,
} from "./SettingChrome";
import { ProviderMark } from "./ProviderMark";
import type { SettingsHost } from "./host";

type Draft = {
  id?: string;
  name: string;
  vendor: string;
  endpoint: string;
  model: string;
  models: string[];
  apiKey: string;
  makeDefault: boolean;
  hasKey?: boolean;
};

/** 取出地址里的主机。url 为假时用空字符串，去掉首尾空白后，看是否包含，做替换，为假时走另一支，作为分支结果，作为后备值，拼进字符串。 */
function hostOf(url: string): string {
  const raw = (url || "").trim();
  if (!raw) return "";
  try {
    return new URL(raw.includes("://") ? raw : `https://${raw}`).host;
  } catch {
    return raw.replace(/^https?:\/\//, "").split("/")[0] || raw;
  }
}

/** 把已保存的对话服务商收成草稿。p 读取 id、name、vendor、endpoint、model、models 等。 */
function fromRow(p: ChatProvider): Draft {
  return {
    id: p.id,
    name: p.name,
    vendor: p.vendor || "custom",
    endpoint: p.endpoint,
    model: p.model,
    models: mergeModelIds(p.model, p.models),
    apiKey: "",
    makeDefault: !!p.isDefault,
    hasKey: p.hasKey,
  };
}

/** 按预设和目录造一份新草稿。id 传给 providerPreset，传给 applyProviderPreset。catalog 传给 modelsForProvider。makeDefault 写入字段 makeDefault。 */
function fromPreset(id: string, catalog: ModelsDevCatalog | null, makeDefault: boolean): Draft {
  const preset = providerPreset(id);
  const next = applyProviderPreset(id);
  const vendor = preset?.id || "custom";
  const model = next?.model || preset?.model || "";
  const models = mergeModelIds(model, next?.models || preset?.models);
  const cats = modelsForProvider(catalog, vendor);
  const pick = cats.find((m) => m.id === model) || cats.find((m) => models.includes(m.id)) || cats[0];
  return {
    name: preset?.label || vendor,
    vendor,
    endpoint: next?.baseUrl || preset?.baseUrl || "",
    model: pick?.id || model,
    models: mergeModelIds(pick?.id, models),
    apiKey: "",
    makeDefault,
    hasKey: false,
  };
}

/** 两份草稿的可见字段是否一样。a 读取 name、vendor、endpoint、model、makeDefault、apiKey 等。b 读取 name、vendor、endpoint、model、makeDefault、apiKey 等。 */
function sameDraft(a: Draft, b: Draft): boolean {
  return (
    a.name === b.name &&
    a.vendor === b.vendor &&
    a.endpoint === b.endpoint &&
    a.model === b.model &&
    a.makeDefault === b.makeDefault &&
    a.apiKey === b.apiKey &&
    a.models.join(",") === b.models.join(",")
  );
}

/** ProviderSettings 列出对话服务商，并能新增、保存和探测。host 读取 health，调用 refresh。 */
export function ProviderSettings({ host }: { host: SettingsHost }) {
  const copy = useCopy();
  const reduced = useMotionReduced();
  const fade = motionTransition(reduced, DURATION);
  const [rows, setRows] = useState<ChatProvider[]>(host.health.chatProviders || []);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [baseline, setBaseline] = useState<Draft | null>(null);
  const [picking, setPicking] = useState(false);
  const [busy, setBusy] = useState("");
  const [pending, setPending] = useState<ChatProvider | null>(null);
  const catalog = useModelCatalog((s) => s.catalog);
  const selected = draft?.id ? rows.find((p) => p.id === draft.id) : undefined;
  const dirty = !!draft && (!baseline || !sameDraft(draft, baseline));
  const cloud = rows.filter((p) => p.vendor !== "local" && !p.id.startsWith("local."));
  const empty = cloud.length === 0;

  /** 重新拉取对话服务商。 */
  async function refresh() {
    try {
      setRows(await api.listChatProviders());
    } catch (e) {
      toast.error(api.errMessage(e));
    }
    await host.refresh?.();
  }

  useEffect(() => {
    void refresh();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- 只在打开时拉一次
  }, []);

  /** 打开一份草稿。next 读取 models，传给 setDraft，展开传递。 */
  function openDraft(next: Draft) {
    setPicking(false);
    setDraft(next);
    setBaseline({ ...next, models: [...next.models] });
  }

  /** 关掉正在编辑的草稿。 */
  function closeEditor() {
    setDraft(null);
    setBaseline(null);
    setPicking(false);
  }

  /** 开始新增一家服务商。 */
  function startAdd() {
    setDraft(null);
    setBaseline(null);
    setPicking(true);
  }

  /** 保存草稿，可以选择留在编辑里。d 读取 model、models、id、name、vendor、endpoint 等。keepOpen 为真时才继续。 */
  async function save(d: Draft, keepOpen = false): Promise<ChatProvider | null> {
    setBusy("save");
    try {
      const models = mergeModelIds(d.model, d.models);
      const out = await api.upsertChatProvider(
        {
          id: d.id,
          name: (d.name.trim() || providerPreset(d.vendor)?.label || d.vendor).trim(),
          vendor: d.vendor || "custom",
          endpoint: d.endpoint.trim().replace(/\/+$/, ""),
          model: d.model.trim() || models[0] || "",
          models,
          make_default: d.makeDefault || rows.length === 0,
          active: true,
        },
        d.apiKey,
      );
      toast.success(copy.app.controlSaved);
      await refresh();
      if (keepOpen) {
        const next = fromRow(out);
        setDraft(next);
        setBaseline(next);
      } else {
        closeEditor();
      }
      return out;
    } catch (e) {
      toast.error(api.errMessage(e));
      return null;
    } finally {
      setBusy("");
    }
  }

  /** 探测当前草稿的连接。 */
  async function testCurrent() {
    if (!draft) return;
    let id = draft.id;
    if (dirty || !id) {
      const saved = await save(draft, true);
      if (!saved) return;
      id = saved.id;
    }
    setBusy("test");
    try {
      const r = await api.testProvider(id);
      if (r?.ok) toast.success(copy.settings.testOk);
      else toast.error(String(r?.error || copy.settings.testFail));
    } catch (e) {
      toast.error(api.errMessage(e));
    } finally {
      setBusy("");
    }
  }

  /** 把这一家设成默认。p 读取 id。 */
  async function setDefault(p: ChatProvider) {
    try {
      await api.setDefaultChatProvider(p.id);
      await refresh();
      if (draft?.id === p.id) {
        const next = { ...draft, makeDefault: true };
        setDraft(next);
        if (baseline) setBaseline({ ...baseline, makeDefault: true });
      }
    } catch (e) {
      toast.error(api.errMessage(e));
    }
  }

  // 一家都没有时先出厂商表；挑了一家就要让位给编辑器，否则第一家永远填不进去。
  const showPicker = picking || (empty && !draft);

  return (
    <>
      {empty ? null : (
        <SettingSection
          id="provider-account"
          title={copy.settings.sections.providerAccount}
          headerActions={
            <Button size="sm" variant="lift" onClick={startAdd}>
              <Plus aria-hidden />
              {copy.settings.addProvider}
            </Button>
          }
        >
          {cloud.map((p) => {
            const open = draft?.id === p.id;
            /** 点这一行：开着就收起，否则打开它的编辑器。 */
            const toggle = () => {
              if (open) closeEditor();
              else openDraft(fromRow(p));
            };
            return (
              <div key={p.id}>
                <div className="flex items-center gap-3">
                  <button
                    type="button"
                    className="flex min-w-0 flex-1 items-center gap-3 text-left"
                    aria-expanded={open}
                    onClick={toggle}
                  >
                    <ProviderMark id={p.vendor} className="size-8" />
                    <span className="min-w-0 flex-1">
                      <span className="flex items-center gap-2">
                        <span className="truncate text-ui-body-l leading-[1.45] text-foreground">{p.name || p.vendor}</span>
                        {p.isDefault ? (
                          <span className="shrink-0 rounded-full bg-lift px-1.5 py-px text-ui-badge font-medium text-muted">
                            {copy.settings.defaultBadge}
                          </span>
                        ) : null}
                      </span>
                      <span className="mt-0.5 block truncate text-ui-footnote leading-[1.4] text-muted">
                        {[p.model, hostOf(p.endpoint)].filter(Boolean).join(" · ") || hostOf(p.endpoint) || "—"}
                      </span>
                    </span>
                  </button>
                  <div className="flex shrink-0 items-center gap-1">
                    {p.hasKey ? null : (
                      <span className="rounded-full bg-danger/10 px-2 py-0.5 text-ui-caption font-medium text-danger">
                        {copy.settings.noKey}
                      </span>
                    )}
                    {p.isDefault ? null : (
                      <button
                        type="button"
                        className="rounded-full px-2 py-0.5 text-ui-caption font-medium text-muted transition-colors hover:bg-lift hover:text-foreground"
                        onClick={() => void setDefault(p)}
                      >
                        {copy.settings.setDefault}
                      </button>
                    )}
                  </div>
                  {/* 箭头排在最右，每一行都对齐；它只是这一行按钮的延伸，读屏不重复念。 */}
                  <button type="button" tabIndex={-1} aria-hidden className="grid size-6 shrink-0 place-items-center rounded-md text-muted/70 transition-colors hover:text-foreground" onClick={toggle}>
                    <ChevronDown className={cn("size-4 transition-transform duration-200", open ? "rotate-0" : "-rotate-90")} />
                  </button>
                </div>
              </div>
            );
          })}
        </SettingSection>
      )}

      <AnimatePresence mode="wait">
        {showPicker ? (
          <motion.div key="picker" initial={reduced ? false : { opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} exit={reduced ? undefined : { opacity: 0, y: 6 }} transition={fade}>
            <SettingSection
              id="provider-pick"
              title={copy.settings.pickVendor}
              description={copy.settings.providerTemplateHint}
            >
              <div className="-mx-1.5 grid grid-cols-2 gap-1 sm:grid-cols-3 xl:grid-cols-4">
                {PROVIDER_PRESETS.map((p) => (
                  <button
                    type="button"
                    key={p.id}
                    onClick={() => openDraft(fromPreset(p.id, catalog, empty))}
                    className="flex items-center gap-2.5 rounded-md px-2 py-2 text-left transition-colors hover:bg-lift/70"
                  >
                    <ProviderMark id={p.id} className="size-8" />
                    <span className="min-w-0">
                      <span className="block truncate text-ui-body font-medium text-foreground">{p.label}</span>
                      <span className="block truncate text-ui-caption text-muted">{p.id === "custom" ? copy.settings.customProvider : p.model || hostOf(p.baseUrl)}</span>
                    </span>
                  </button>
                ))}
              </div>
              {empty ? null : (
                <div className="flex justify-end">
                  <Button size="sm" variant="ghost" onClick={() => setPicking(false)}>
                    {copy.settings.backToList}
                  </Button>
                </div>
              )}
            </SettingSection>
          </motion.div>
        ) : draft ? (
          <motion.div key={draft.id || "new"} initial={reduced ? false : { opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} exit={reduced ? undefined : { opacity: 0, y: 6 }} transition={fade}>
            <ProviderEditor
              draft={draft}
              setDraft={setDraft}
              selected={selected}
              busy={busy}
              canDelete={!!draft.id && rows.length > 1}
              onTest={() => void testCurrent()}
              onDelete={() => {
                const row = rows.find((p) => p.id === draft.id);
                if (row) setPending(row);
              }}
              onClose={closeEditor}
            />
          </motion.div>
        ) : null}
      </AnimatePresence>

      <SettingsSaveBar
        open={dirty && !!draft && !picking}
        saveLabel={copy.settings.saveProvider}
        onDiscard={() => {
          if (baseline) setDraft({ ...baseline, models: [...baseline.models] });
          else closeEditor();
        }}
        onSave={() => {
          if (!draft) return;
          if (!draft.endpoint.trim()) {
            toast.error(copy.settings.needEndpoint);
            return;
          }
          if (!draft.id && !draft.apiKey.trim()) {
            toast.error(copy.settings.needKey);
            return;
          }
          void save(draft);
        }}
      />

      <ConfirmDialog
        open={!!pending}
        title={copy.video.delete}
        body={copy.settings.deleteProvider}
        danger
        confirmLabel={copy.video.delete}
        onCancel={() => setPending(null)}
        onConfirm={async () => {
          if (!pending) return;
          try {
            await api.deleteChatProvider(pending.id);
            if (draft?.id === pending.id) closeEditor();
            setPending(null);
            await refresh();
          } catch (e) {
            toast.error(api.errMessage(e));
          }
        }}
      />
    </>
  );
}

/**
 * 编辑一家对话服务商的地址、模型和密钥。
 * draft 读取 vendor、id、name、endpoint、hasKey、apiKey 等，展开传递。
 * setDraft 被调用，并传入 { ...draft, ...p }。
 * selected 读取 name，为空时不读。
 * busy 为假时走另一支。
 * canDelete 为真时才继续。
 * onTest 写到 Button 的 onClick。
 * onDelete 写到 Button 的 onClick。
 * onClose 写到 Button 的 onClick。
 */
function ProviderEditor({
  draft,
  setDraft,
  selected,
  busy,
  canDelete,
  onTest,
  onDelete,
  onClose,
}: {
  draft: Draft;
  setDraft: (d: Draft) => void;
  selected?: ChatProvider;
  busy: string;
  canDelete: boolean;
  onTest: () => void;
  onDelete: () => void;
  onClose: () => void;
}) {
  const copy = useCopy();
  const keyRef = useRef<HTMLInputElement>(null);
  const catalog = useModelCatalog((s) => s.catalog);
  const catalogLoading = useModelCatalog((s) => s.loading);
  const catalogError = useModelCatalog((s) => s.error);
  const refreshCatalog = useModelCatalog((s) => s.load);
  /** 把改动写回草稿。p 展开传递。 */
  const patch = (p: Partial<Draft>) => setDraft({ ...draft, ...p });
  const hint =
    draft.vendor === "claude" ? copy.settings.presetHintClaude
    : draft.vendor === "azure" ? copy.settings.presetHintAzure
    : draft.vendor === "custom" ? copy.settings.presetHintCustom
    : undefined;

  useEffect(() => {
    if (!draft.id) keyRef.current?.focus();
  }, [draft.id, draft.vendor]);

  return (
    <SettingSection
      id="provider-edit"
      title={draft.id ? (draft.name || selected?.name || copy.settings.sections.providerAccount) : copy.settings.editorNew}
    >
      {hint ? <p className="text-ui-body leading-[1.5] text-muted">{hint}</p> : null}

      <Field label={copy.settings.providerName}>
        <Input className={CONTROL_LG} value={draft.name} onChange={(e) => patch({ name: e.target.value })} />
      </Field>
      <Field label={copy.settings.baseUrl}>
        <Input
          className={cn(CONTROL_LG, "font-mono")}
          value={draft.endpoint}
          onChange={(e) => patch({ endpoint: e.target.value })}
          onBlur={() => patch({ endpoint: draft.endpoint.trim().replace(/\/+$/, "") })}
        />
      </Field>
      <Field label={copy.settings.apiKey} hint={draft.hasKey && !draft.apiKey ? copy.settings.keepKey : copy.settings.apiKeyPh}>
        <Input
          ref={keyRef}
          className={CONTROL_LG}
          type="password"
          placeholder={draft.hasKey ? "••••••••" : copy.settings.apiKeyPh}
          value={draft.apiKey}
          onChange={(e) => patch({ apiKey: e.target.value })}
        />
      </Field>

      <SettingRow title={copy.settings.useForNewChats} list>
        <Switch checked={draft.makeDefault} onCheckedChange={(on) => patch({ makeDefault: on })} />
      </SettingRow>

      <div className="flex flex-col gap-[var(--space-item)]">
        <div>
          <div className="text-ui-body-l leading-[1.45] text-foreground">{copy.settings.modelsCsv}</div>
          <p className="mt-0.5 text-ui-body leading-[1.5] text-muted">{copy.settings.composerModelsHint}</p>
        </div>
        <ModelTokens
          models={draft.models}
          current={draft.model}
          onCurrent={(model) => patch({ model, models: mergeModelIds(model, draft.models) })}
          onRemove={(id) => {
            const models = draft.models.filter((m) => m !== id);
            const model = draft.model === id ? (models[0] || "") : draft.model;
            patch({ model, models });
          }}
        />
        <AddModelRow
          onAdd={(id) => patch({ model: draft.model || id, models: mergeModelIds(draft.models, id) })}
        />
        <CatalogBrowse
          vendor={draft.vendor}
          catalog={catalog}
          current={draft.model}
          selected={draft.models}
          loading={catalogLoading}
          error={catalogError}
          onPick={(id) => patch({ model: id, models: mergeModelIds(draft.models, id) })}
          onRefresh={refreshCatalog}
        />
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" variant="ghost" onClick={onClose}>{copy.settings.backToList}</Button>
        <span className="flex-1" />
        {canDelete ? (
          <Button size="sm" variant="ghost" className="text-danger hover:text-danger" onClick={onDelete}>
            {copy.video.delete}
          </Button>
        ) : null}
        <Button size="sm" variant="lift" disabled={!!busy || !draft.endpoint.trim()} onClick={onTest}>
          {copy.settings.testConnection}
        </Button>
      </div>
    </SettingSection>
  );
}

/** 列出已选模型，并能去掉。models 读取 length，做映射。current 与 id 比较是否相等。onCurrent 被调用，并传入 id。onRemove 被调用，并传入 id。 */
function ModelTokens({
  models,
  current,
  onCurrent,
  onRemove,
}: {
  models: string[];
  current: string;
  onCurrent: (id: string) => void;
  onRemove: (id: string) => void;
}) {
  if (!models.length) return null;
  return (
    <div className="flex flex-wrap gap-1.5" role="list">
      {models.map((id) => {
        const on = id === current;
        return (
          <span
            key={id}
            role="listitem"
            className={cn(
              "inline-flex max-w-full items-center gap-0.5 rounded-full pl-2.5 pr-1 text-ui-footnote font-mono",
              on ? "bg-foreground text-background" : "bg-lift text-foreground",
            )}
          >
            <button
              type="button"
              className="max-w-[14rem] truncate py-1 text-left"
              aria-pressed={on}
              onClick={() => onCurrent(id)}
            >
              {id}
            </button>
            <button
              type="button"
              className={cn("grid size-6 place-items-center rounded-full", on ? "hover:bg-background/15" : "hover:bg-background/70")}
              aria-label={id}
              onClick={() => onRemove(id)}
            >
              <X className="size-3" aria-hidden />
            </button>
          </span>
        );
      })}
    </div>
  );
}

/** 输入一个模型编号再交出去。onAdd 被调用，并传入 id。 */
function AddModelRow({ onAdd }: { onAdd: (id: string) => void }) {
  const copy = useCopy();
  const [value, setValue] = useState("");
  /** 把输入的模型编号交出去并清空。 */
  function commit() {
    const id = value.trim();
    if (!id) return;
    onAdd(id);
    setValue("");
  }
  return (
    <div className="flex items-center gap-2">
      <Input
        className={cn(CONTROL_LG, "font-mono")}
        placeholder={copy.settings.addModelPh}
        value={value}
        onChange={(e) => setValue(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            commit();
          }
        }}
      />
      <Button variant="lift" className="shrink-0" disabled={!value.trim()} onClick={commit}>
        {copy.settings.addModel}
      </Button>
    </div>
  );
}

/**
 * 从目录里挑模型。
 * vendor 为 custom 时返回 null；传给 modelsForProvider。
 * catalog 传给 modelsForProvider。
 * current 与 m.id 比较是否相等。
 * selected 看是否包含。
 * loading 为真时才继续，写到 Button 的 disabled。
 * error 为假时用 —，作为子节点渲染。
 * onPick 被调用，并传入 m.id。
 * onRefresh 被调用，并传入 true。
 */
function CatalogBrowse({
  vendor,
  catalog,
  current,
  selected,
  loading,
  error,
  onPick,
  onRefresh,
}: {
  vendor: string;
  catalog: ModelsDevCatalog;
  current: string;
  selected: string[];
  loading: boolean;
  error: string;
  onPick: (id: string) => void;
  onRefresh: (force?: boolean) => Promise<void>;
}) {
  const copy = useCopy();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const listed = useMemo(() => {
    const all = modelsForProvider(catalog, vendor);
    const q = query.trim().toLowerCase();
    if (!q) return all.slice(0, 24);
    return all.filter((m) => m.id.toLowerCase().includes(q) || (m.name || "").toLowerCase().includes(q)).slice(0, 24);
  }, [catalog, vendor, query]);
  if (vendor === "custom") return null;
  return (
    <div>
      <button
        type="button"
        className="flex w-full items-center justify-between rounded-lg py-1 text-left text-ui-footnote font-medium text-muted hover:text-foreground"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        <span>{copy.settings.browseCatalog}</span>
        <ChevronDown className={cn("size-3.5 transition-transform", open ? "rotate-0" : "-rotate-90")} aria-hidden />
      </button>
      {open ? (
        <div className="mt-2 flex flex-col gap-2">
          <div className="flex items-center gap-2">
            <Input className={CONTROL_LG} placeholder={copy.settings.filterModels} value={query} onChange={(e) => setQuery(e.target.value)} />
            <Button
              size="icon"
              variant="ghost"
              disabled={loading}
              aria-label={copy.settings.catalogRefresh}
              onClick={async () => {
                await onRefresh(true);
                const st = useModelCatalog.getState();
                if (st.error || st.catalog.stale) toast.error(copy.settings.catalogOffline);
                else toast.success(copy.settings.catalogUpdated);
              }}
            >
              <RefreshCw className={cn("size-3.5", loading && "animate-spin")} aria-hidden />
            </Button>
          </div>
          {listed.length ? (
            <ul className="max-h-48 overflow-auto">
              {listed.map((m) => {
                const on = m.id === current;
                const inList = selected.includes(m.id);
                return (
                  <li key={m.id}>
                    <button
                      type="button"
                      className={cn(
                        "flex w-full items-center justify-between gap-3 rounded-md px-2 py-1.5 text-left hover:bg-lift/70",
                        on && "bg-lift",
                      )}
                      onClick={() => onPick(m.id)}
                    >
                      <span className="min-w-0">
                        <span className="block truncate text-ui-body text-foreground">{m.name || m.id}</span>
                        <span className="block truncate font-mono text-ui-caption text-muted">{m.id}</span>
                      </span>
                      <span className="flex shrink-0 items-center gap-2 text-ui-caption tabular-nums text-muted">
                        {formatTokens(m.contextWindow)}
                        {on || inList ? <Check className="size-3.5 text-accent" aria-hidden /> : null}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          ) : (
            <p className="px-1 text-ui-footnote text-muted">{error || "—"}</p>
          )}
        </div>
      ) : null}
    </div>
  );
}

/** 画一带说明的字段。label 用作标签，作为子节点渲染。hint 为真时才继续，作为子节点渲染。children 作为子节点渲染。 */
function Field({ label, hint, children }: { label: string; hint?: string; children: React.ReactNode }) {
  return (
    <label className="flex w-full flex-col gap-[var(--space-item)] text-ui-body-l leading-[1.45] text-foreground">
      <span>
        {label}
        {hint ? <span className="mt-0.5 block text-ui-footnote leading-[1.5] text-muted">{hint}</span> : null}
      </span>
      {children}
    </label>
  );
}
