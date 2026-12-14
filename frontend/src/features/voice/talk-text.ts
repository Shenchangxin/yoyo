/**
 * 拥有：把一轮对话收成能念的句子。不碰麦克风，也不问本地模型。
 */

/** TalkItem 是等一轮回复时要用的字段。 */
export type TalkItem = { key: string; type: string; text: string };

const CHUNK_WEIGHT = 300;

/** speechWeight 跟朗读切句用同一把尺子：中文一个字按 3.5 计，避免一句合成太长。 */
export function speechWeight(text: string): number {
  let total = 0;
  for (const ch of text) {
    const code = ch.codePointAt(0) ?? 0;
    total += code > 0x7f ? 3.5 : 1;
  }
  return total;
}

/** splitTtsChunks 把一段话切成sidecar能一次合成完的小句。短句保持原样。 */
export function splitTtsChunks(text: string): string[] {
  const line = text.trim();
  if (!line) return [];
  if (speechWeight(line) <= CHUNK_WEIGHT) return [line];
  const parts: string[] = [];
  let buf = "";
  const pushHard = (sentence: string) => {
    let piece = "";
    let weight = 0;
    for (const ch of sentence) {
      const add = (ch.codePointAt(0) ?? 0) > 0x7f ? 3.5 : 1;
      if (piece && weight + add > CHUNK_WEIGHT) {
        parts.push(piece);
        piece = ch;
        weight = add;
      } else {
        piece += ch;
        weight += add;
      }
    }
    if (piece) parts.push(piece);
  };
  const flush = () => {
    const sentence = buf.trim();
    buf = "";
    if (!sentence) return;
    if (speechWeight(sentence) <= CHUNK_WEIGHT) parts.push(sentence);
    else pushHard(sentence);
  };
  for (const ch of line) {
    buf += ch;
    if ("。！？.!?\n".includes(ch)) flush();
  }
  flush();
  const packed: string[] = [];
  let cur = "";
  let weight = 0;
  for (const part of parts) {
    const partWeight = speechWeight(part);
    if (cur && weight + partWeight > CHUNK_WEIGHT) {
      packed.push(cur.trim());
      cur = "";
      weight = 0;
    }
    if (cur) {
      const last = cur.codePointAt(cur.length - 1) ?? 0;
      if (last <= 0x7f) {
        cur += " ";
        weight += 1;
      }
    }
    cur += part;
    weight += partWeight;
  }
  if (cur.trim()) packed.push(cur.trim());
  return packed;
}

/** speakable 去掉代码块和链接，收成一段能念的话，最长 2000 字。 */
export function speakable(text: string): string {
  let line = text.replace(/```[\s\S]*?```/g, " ");
  line = line.replace(/`[^`]*`/g, " ");
  line = line.replace(/!\[[^\]]*]\([^)]*\)/g, " ");
  line = line.replace(/\[([^\]]*)]\([^)]*\)/g, "$1");
  line = line.replace(/[#>*_~|[\]()]/g, " ");
  line = line.replace(/\s+/g, " ").trim();
  return Array.from(line).slice(0, 2000).join("");
}

/** replyAfter 取标记之后、最后一条用户消息后面的助手正文。标记是发送前最后一条助手消息。 */
export function replyAfter(items: TalkItem[], marker: string): string {
  let start = 0;
  if (marker) {
    const idx = items.findIndex((item) => item.key === marker);
    if (idx >= 0) start = idx + 1;
  }
  const slice = items.slice(start);
  let lastUser = -1;
  for (let i = 0; i < slice.length; i++) {
    if (slice[i].type === "user") lastUser = i;
  }
  if (lastUser < 0) return "";
  const parts = slice.slice(lastUser + 1).filter((item) => item.type === "assistant" && item.text.trim()).map((item) => item.text.trim());
  return speakable(parts.join("\n"));
}

/** CaptureMode：run 继续听，finish 是人再点一次、要把已经录到的转写出来，abort 丢掉。 */
export type CaptureMode = "run" | "finish" | "abort";

/**
 * captureOutcome 决定这段录音要不要送去转写。
 * 再点一次结束时，只要录到了声音就转写，不等音量门限。
 * 一直没开口、录音也太短，算没听到。abort 丢掉。
 */
export function captureOutcome(mode: CaptureMode, heard: boolean, bytes: number): "blob" | "quiet" | "cancelled" {
  if (mode === "abort") return "cancelled";
  if (bytes < 400) return "quiet";
  if (mode === "finish" || heard) return "blob";
  return "quiet";
}

/** assistantMarker 是发送前最后一条助手消息的 key。没有助手消息时用最后一条的 key。 */
export function assistantMarker(items: TalkItem[]): string {
  for (let i = items.length - 1; i >= 0; i--) {
    if (items[i].type === "assistant" && items[i].key) return items[i].key;
  }
  return items.length ? items[items.length - 1].key : "";
}
