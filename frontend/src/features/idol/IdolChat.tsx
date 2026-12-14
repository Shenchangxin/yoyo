/**
 * 拥有：偶像对话的消息列表、输入区，以及只读、结束和冷却条。
 * 不拥有：发送、换段和打开工作的请求，那些交给回调。
 * 这是投影，不改服务端。照片气泡按 id 读取 blob，不改会话。
 */

import { useEffect, useRef, useState } from "react";
import { Phone } from "lucide-react";
import { Button } from "../../components/ui/button";
import { ChatBorder } from "../session-chrome/ChatBorder";
import PromptBar from "../session-chrome/PromptBar";
import { EmptyState } from "../../components/ui/empty-state";
import * as api from "../../lib/client";
import { useCopy } from "../../lib/i18n";
import { str } from "../../lib/normalize";
import { cn } from "../../lib/utils";
import { clock, hexAlpha, imageURL, type Idol, type Line } from "./model";
import { VoiceTalk } from "../voice/VoiceTalk";
import { ReadAloud } from "../voice/ReadAloud";
import { playIdolSpeech } from "./speech";

/**
 * IdolChat 渲染消息、待发送句和输入区。靠近底部时跟着滚。只读、结束或冷却时换成对应的底栏。回车发送，Shift+回车换行。
 * props 读取 viewingTitle、ended、cooling、lines、pending、sending 等，调用 onSend，调用 onWork，调用 onText。
 */
export function IdolChat(props: {
  idol: Idol;
  lines: Line[];
  pending: string;
  sending: boolean;
  notice: string;
  text: string;
  work: boolean;
  canWork: boolean;
  ended: boolean;
  cooling: string;
  viewingTitle: string;
  ready: boolean;
  giftNames: Record<string, string>;
  onText: (v: string) => void;
  onWork: (v: boolean) => void;
  onSend: () => void;
  /** onVoice 把听到的话送出去。返回要念的那句；false 表示已经念过；null 表示没送出去。 */
  onVoice?: (text: string) => Promise<string | null | false>;
  onNewChat: () => void;
  onOpenGifts: () => void;
  onBack: () => void;
  onOpenWork: (id: string) => void;
}) {
  const c = useCopy().idol;
  const scroller = useRef<HTMLDivElement>(null);
  const stick = useRef(true);
  const locked = !!props.viewingTitle || props.ended || !!props.cooling;

  useEffect(() => {
    const el = scroller.current;
    if (!el || !stick.current) return;
    el.scrollTop = el.scrollHeight;
  }, [props.lines, props.pending, props.sending]);

  return (
    <div className="flex min-h-0 flex-1 flex-col" data-testid="idol-chat">
      <div
        ref={scroller}
        className="min-h-0 flex-1 overflow-auto px-4 py-4"
        onScroll={(e) => {
          const el = e.currentTarget;
          stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
        }}
      >
        {!props.ready ? (
          <div className="grid h-full place-items-center text-ui-body text-muted">{c.loading}</div>
        ) : props.lines.length === 0 && !props.pending ? (
          <EmptyState
            icon={<Phone className="size-5" />}
            title={c.emptyChat.replace("{name}", props.idol.name)}
            body={props.cooling ? undefined : c.emptyChatHint}
          />
        ) : (
          <div className="mx-auto flex max-w-2xl flex-col gap-2">
            {props.lines.map((line, i) => (
              <Bubble
                key={line.id || i}
                line={line}
                idolId={props.idol.id}
                color={props.idol.color}
                giftNames={props.giftNames}
                who={props.idol.name}
                c={c}
                onOpenWork={props.onOpenWork}
              />
            ))}
            {props.pending ? (
              <Bubble line={{ id: "pending", role: "user", text: props.pending }} idolId="" color={props.idol.color} giftNames={{}} who="" c={c} onOpenWork={props.onOpenWork} />
            ) : null}
            {props.sending ? <p className="text-ui-footnote text-muted">{c.thinking}</p> : null}
          </div>
        )}
      </div>
      {props.notice ? (
        <div role="status" className="border-t border-warning/30 bg-warning/10 px-4 py-2 text-ui-footnote text-warning">{props.notice}</div>
      ) : null}
      {props.viewingTitle ? (
        <div className="flex items-center gap-3 border-t border-border bg-background px-4 py-3">
          <p className="min-w-0 flex-1 text-ui-body text-muted">{c.readOnly} · {props.viewingTitle}</p>
          <Button size="sm" variant="lift" onClick={props.onBack}>{c.backToCurrent}</Button>
        </div>
      ) : props.ended ? (
        <div className="flex flex-wrap items-center gap-3 border-t border-border bg-background px-4 py-3">
          <p className="min-w-0 flex-1 text-ui-body text-muted">{c.ended}</p>
          {props.cooling ? <Button size="sm" variant="lift" onClick={props.onOpenGifts}>{c.give}</Button> : null}
          <Button size="sm" onClick={props.onNewChat}>{c.newChat}</Button>
        </div>
      ) : props.cooling ? (
        <div className="flex flex-wrap items-center gap-3 border-t border-border bg-background px-4 py-3">
          <p className="min-w-0 flex-1 text-ui-body text-muted">{c.cooldownUntil.replace("{time}", props.cooling)}</p>
          <Button size="sm" variant="lift" onClick={props.onOpenGifts}>{c.give}</Button>
        </div>
      ) : (
        <div className="idol-chat-dock">
          {props.canWork ? (
            <label className="idol-chat-work" title={c.workHint}>
              <input type="checkbox" checked={props.work} onChange={(e) => props.onWork(e.target.checked)} />
              {c.work}
            </label>
          ) : null}
          <ChatBorder className="chat-border-fit" active={props.sending} radius={26}>
            <PromptBar
              slim
              plainSend
              className="is-idol"
              radius={26}
              background="var(--background)"
              color="var(--foreground)"
              sparkColor="var(--accent)"
              value={props.text}
              onValueChange={props.onText}
              placeholder={c.placeholder}
              label={c.placeholder}
              sendLabel={c.send}
              disabled={props.sending || locked}
              accessory={props.onVoice && !locked ? (
                <VoiceTalk disabled={props.sending} onSend={props.onVoice} />
              ) : null}
              onSend={() => { if (!locked) props.onSend(); }}
            />
          </ChatBorder>
        </div>
      )}
    </div>
  );
}

/** 好感变化只说升还是降，具体数值放在悬停提示里：她要像一个人，不像一张计分表。 */
function AffinityMark(props: { delta: number; up: string; down: string; className?: string }) {
  return (
    <span className={cn("tabular-nums", props.className)} title={props.delta > 0 ? `+${props.delta}` : String(props.delta)}>
      {props.delta > 0 ? `${props.up} ↑` : `${props.down} ↓`}
    </span>
  );
}

/** 渲染一行用户、偶像或事件。偶像带照片（或正在拍、没发出去）、好感变化或工作会话时给出对应块。props 读取 line、giftNames、color、c，调用 onOpenWork。 */
function Bubble(props: {
  line: Line;
  idolId: string;
  color: string;
  giftNames: Record<string, string>;
  who: string;
  c: ReturnType<typeof useCopy>["idol"];
  onOpenWork: (id: string) => void;
}) {
  const { line, c } = props;
  if (line.role === "event") {
    const gift = line.gift ? (props.giftNames[line.gift] || line.text) : "";
    const text = line.event === "hung_up" ? c.eventHungUp.replace("{name}", props.who)
      : line.event === "ended" ? c.eventEnded
      : gift ? c.eventGift.replace("{name}", props.who).replace("{gift}", gift) : line.text;
    if (!text) return null;
    return (
      <div className="py-1 text-center text-ui-footnote text-muted">
        {text}
        {line.delta ? <AffinityMark className="ml-2" delta={line.delta} up={c.affinityUp} down={c.affinityDown} /> : null}
      </div>
    );
  }
  const mine = line.role === "user";
  return (
    <div className={cn("flex", mine ? "justify-end" : "justify-start")}>
      <div
        className={cn("max-w-[80%] rounded-xl px-3 py-2 text-ui-body leading-relaxed", mine ? "bg-foreground text-background" : "text-foreground")}
        style={mine ? undefined : { background: hexAlpha(props.color, 0.16) }}
      >
        <div className={cn("mb-0.5 text-ui-badge", mine ? "text-background/70" : "text-muted")}>
          {mine ? c.you : null}
          {line.at ? <span className="ml-2 tabular-nums">{clock(line.at)}</span> : null}
        </div>
        {line.text ? <p className="whitespace-pre-wrap">{line.text}</p> : null}
        {!mine && line.text && props.idolId ? (
          <ReadAloud
            text={line.text}
            speak={async (text) => {
              const ok = await playIdolSpeech(props.idolId, text, { localOnly: true });
              if (!ok) throw new Error("VOICE_NOT_RUNNING");
            }}
          />
        ) : null}
        {line.role === "idol" && line.photo ? <BlobImage id={line.photo} /> : null}
        {line.role === "idol" && !line.photo && line.photoState === "pending" ? (
          <div className="mt-2 grid h-24 w-40 animate-pulse place-items-center rounded-xl bg-black/5 text-ui-caption text-muted">{c.photoPending}</div>
        ) : null}
        {line.role === "idol" && line.photoState === "failed" ? (
          <div className="mt-1 text-ui-caption text-muted">{c.photoFailed}</div>
        ) : null}
        {line.role === "idol" && line.delta ? (
          <div className="mt-1 text-ui-caption text-muted"><AffinityMark delta={line.delta} up={c.affinityUp} down={c.affinityDown} /></div>
        ) : null}
        {line.role === "idol" && line.work ? (
          <button type="button" className="mt-1 text-ui-footnote underline" onClick={() => props.onOpenWork(line.work || "")}>{c.openWork}</button>
        ) : null}
      </div>
    </div>
  );
}

/** 按 blob id 读取图片并显示。还没有数据时留一块空位。 */
function BlobImage({ id }: { id: string }) {
  const [src, setSrc] = useState("");
  useEffect(() => {
    let stop = false;
    void api.idolCall("blob", { id }).then((o) => {
      const data = str(o?.data);
      if (!stop && data) setSrc(imageURL(data));
    }).catch(() => {});
    return () => { stop = true; };
  }, [id]);
  if (!src) return <div className="mt-2 h-24 w-40 rounded-xl bg-black/5" />;
  return <img alt="" src={src} className="mt-2 max-h-56 rounded-xl object-cover" />;
}
