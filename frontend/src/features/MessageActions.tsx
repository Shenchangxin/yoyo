/**
 * 拥有：主会话里一条消息的「删除」入口：哪些消息能删、删除按钮长什么样，以及把删除请求交给谁的 context。
 * 不拥有：确认对话框和真正的删除（App 与 useWorkstation），也不拥有删除后怎么收拾关联数据（Go 的 DeleteMessage）。
 */

import { createContext, useContext } from "react";
import { Trash2 } from "lucide-react";
import { useCopy } from "../lib/i18n";
import type { Item } from "../lib/protocol";

/** MessageDeleteTarget 是一次删除请求。turn 是用户消息，连同同一回合的回复一起删；note 是主会话里的简报或开口短讯。 */
export type MessageDeleteTarget = { id: string; kind: "turn" | "note"; title: string };

/** MessageActions 把删除入口交给消息行。没有 onDelete 时（不是主会话、紧凑视图）不显示删除按钮。 */
export const MessageActions = createContext<{ onDelete?: (target: MessageDeleteTarget) => void }>({});

/** deleteTargetOf 认出能删的消息：带编号的用户消息，以及带编号的简报和开口短讯。改道、交接、流式中的、没有编号的都不能删。 */
export function deleteTargetOf(item: Item): MessageDeleteTarget | null {
  const id = typeof item.payload?.id === "string" ? item.payload.id.trim() : "";
  if (!id || item.delta) return null;
  if (item.type === "user") {
    if (item.source === "steer" || item.source === "handover") return null;
    return { id, kind: "turn", title: item.text.trim().slice(0, 80) };
  }
  if (item.type === "assistant") {
    const kind = String(item.payload?.kind || "");
    if (kind === "brief" || kind === "speak" || kind === "reach") {
      return { id, kind: "note", title: String(item.payload?.name || item.payload?.chip || item.text).trim().slice(0, 80) };
    }
  }
  return null;
}

/** DeleteMessageButton 是消息行上的一个小垃圾桶，悬停或键盘聚焦到这一行时才显示。认不出能删的消息、或没有 onDelete 时不渲染。 */
export function DeleteMessageButton({ item, className }: { item: Item; className?: string }) {
  const copy = useCopy();
  const { onDelete } = useContext(MessageActions);
  const target = onDelete ? deleteTargetOf(item) : null;
  if (!onDelete || !target) return null;
  return (
    <button
      type="button"
      className={`inline-flex h-6 items-center gap-1 rounded-md px-1.5 text-ui-caption font-medium text-muted transition-colors duration-[var(--duration-fast)] hover:bg-lift hover:text-danger focus-visible:text-danger ${className || ""}`}
      aria-label={copy.transcript.deleteMessage}
      title={copy.transcript.deleteMessage}
      data-testid="delete-message"
      onClick={(e) => {
        e.stopPropagation();
        onDelete(target);
      }}
    >
      <Trash2 className="size-3.5" aria-hidden />
    </button>
  );
}
