/**
 * 拥有：设置页页头下面的一条状态摘要：当前模型、已花费和上限、是否隔离、是否暂停。
 * 不拥有：这些值怎么来。只读 host.health 和 host.cfg，不调用 api，也不编造 Health 里没有的数据。
 */
import { useCopy } from "../../lib/i18n";
import { cn } from "../../lib/utils";
import type { SettingsHost } from "./host";

/** 把美元写成两位小数。 */
function usd(n: number): string {
  return `$${(Number.isFinite(n) ? n : 0).toFixed(2)}`;
}

/** 把模板里花括号里的名字换成值。 */
function fill(text: string, vars: Record<string, string>): string {
  return text.replace(/\{(\w+)\}/g, (_, key: string) => vars[key] ?? "");
}

/** SettingsGlance 画一排状态小项。预算上限为 0 表示不设上限。host 读取 health、cfg。 */
export function SettingsGlance({ host }: { host: SettingsHost }) {
  const g = useCopy().settings.glance;
  const health = host.health;
  const model = health?.model || host.cfg?.model || "";
  const cap = Number(health?.budgetUsd ?? host.cfg?.maxBudgetUsd ?? 0);
  const used = Number(health?.usageUsd ?? 0);
  const spend = cap > 0
    ? fill(g.spendOf, { used: usd(used), cap: usd(cap) })
    : fill(g.spendOpen, { used: usd(used) });
  const items: { id: string; label: string; value: string; warn?: boolean }[] = [
    { id: "model", label: g.model, value: model || g.modelNone },
    { id: "spend", label: g.spend, value: spend, warn: cap > 0 && used >= cap },
    { id: "isolation", label: "", value: health?.isolated ? g.isolated : g.open },
  ];
  if (health?.paused) items.push({ id: "paused", label: "", value: g.paused, warn: true });
  return (
    <dl className="mt-4 flex flex-wrap items-center gap-x-5 gap-y-1.5 rounded-lg bg-lift/60 px-3 py-2" data-testid="settings-glance">
      {items.map((item) => (
        <div key={item.id} className="flex min-w-0 items-baseline gap-1.5">
          {item.label ? <dt className="text-ui-caption text-muted">{item.label}</dt> : null}
          <dd className={cn("truncate text-ui-footnote tabular-nums", item.warn ? "text-warning" : "text-foreground")}>{item.value}</dd>
        </div>
      ))}
    </dl>
  );
}
