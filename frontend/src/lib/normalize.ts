/**
 * 拥有：从 Wails 和 JSON 的松散形状里取出字段、数组、字符串、数字、布尔和错误正文。
 * 不拥有：具体接口的类型。
 */

import { copy } from "./copy";

/** 剪辑和导入抛出的英文句子换成当前语言。对不上就原样返回。msg 是错误正文。 */
function localizeCutError(msg: string): string {
  const c = copy.video.conductor;
  const exact: Record<string, string> = {
    "unknown error": c.errUnknown,
    "source hash required": c.needHash,
    "source hash or canvas resource required": c.needHash,
    "resource has no CAS hash": c.needHash,
    "upload did not return a CAS hash": c.needHash,
    "ingest a source first": c.errNeedSource,
    "no cuts to apply": c.errNoCuts,
    "no video": c.errNoVideo,
    "no video to mix": c.errNoMix,
    "no audio": c.errNoAudio,
    "no speech or music stem": c.errNoStem,
    "need video and captions — transcribe or set caption text first": c.errNeedCaptions,
    "no dub text — transcribe or pass text": c.errNoDub,
    "cue not found": c.errCue,
    "cut project not found": c.errCutMissing,
    "session and project required": c.errNoBind,
    "no cut project bound — pass id or bind first": c.errNoBind,
    "reference hash required": c.errNeedRef,
    "clip url required": c.errClipUrl,
    "clip too large to copy into cut": copy.composer.clipTooLarge,
    "cut project was not created": c.errCutCreate,
  };
  if (exact[msg]) return exact[msg];
  if (msg.startsWith("unknown stem ")) return c.errUnknownStem;
  if (msg.startsWith("fetch clip failed")) return c.errFetchClip;
  if (msg.startsWith("source changed while ")) return c.errSourceChanged;
  return msg;
}

/** pick 按顺序返回对象上第一个既不是 undefined 也不是 null 的字段。不是对象时返回 undefined。v 判断是否为空，按下标读取，用 typeof 看类型。keys 用来遍历。 */
export function pick(v: any, ...keys: string[]): any {
  if (v == null || typeof v !== "object") return undefined;
  for (const k of keys) {
    if (v[k] !== undefined && v[k] !== null) return v[k];
  }
  return undefined;
}

/** asArray 本身是数组则用它。否则依次取 result、sessions、events、Events、hunks。都没有则空数组。value 判断是否为空，读取 result、sessions、events、Events、hunks，用 typeof 看类型，传给 Array.isArray。 */
export function asArray(value: any): any[] {
  if (Array.isArray(value)) return value;
  if (value == null) return [];
  if (typeof value !== "object") return [];
  if (Array.isArray(value.result)) return value.result;
  if (Array.isArray(value.sessions)) return value.sessions;
  if (Array.isArray(value.events)) return value.events;
  if (Array.isArray(value.Events)) return value.Events;
  if (Array.isArray(value.hunks)) return value.hunks;
  return [];
}

/** str 转成字符串。null 或 undefined 用回退。v 为 null 时返回 fallback，否则交给 String；转成字符串，判断是否为空。fallback 原样返回。 */
export function str(v: any, fallback = ""): string {
  if (v == null) return fallback;
  return String(v);
}

/** num 转成有限数字。否则用回退。v 转成数字后，作为分支结果，传给 Number.isFinite。fallback 作为分支结果。 */
export function num(v: any, fallback = 0): number {
  const n = Number(v);
  return Number.isFinite(n) ? n : fallback;
}

/**
 * asBool 收紧 Wails 和 JSON 的真值包装。Promise 或光秃对象不当成真。数字非 0 为真。字符串认 true、1、yes。对象只认 running、result、value；仅有 ok 且没有 running 时为假。
 * v 去掉首尾空白，转成小写，与 0 比较是否不等，读取 running、result、value、ok，为真时才继续，用 typeof 看类型，有的分支原样返回。
 */
export function asBool(v: any): boolean {
  if (typeof v === "boolean") return v;
  if (typeof v === "number") return v !== 0;
  if (typeof v === "string") {
    const s = v.trim().toLowerCase();
    return s === "true" || s === "1" || s === "yes";
  }
  if (v && typeof v === "object") {
    if (typeof v.running === "boolean") return v.running;
    if (typeof v.result === "boolean") return v.result;
    if (typeof v.value === "boolean") return v.value;
    if (typeof v.ok === "boolean" && v.running === undefined) return false;
  }
  return false;
}

/** bool 与 asBool 相同。v 原样返回。 */
export function bool(v: any): boolean {
  return asBool(v);
}

/** boolOr null 或 undefined 用回退，其余走 asBool。v 判断是否为空，有的分支原样返回。fallback 原样返回。 */
export function boolOr(v: any, fallback: boolean): boolean {
  if (v === undefined || v === null) return fallback;
  return asBool(v);
}

/** errMessage 取出错误正文，原因还没包含在正文里时接上。剪辑相关的英文句子换成当前语言。没有错误时为当前语言的「出了点问题」。e 为假时走本地化；转成字符串，用 typeof 看类型，作为分支结果，有的分支原样返回。 */
export function errMessage(e: any): string {
  if (!e) return localizeCutError("unknown error");
  if (typeof e === "string") return localizeCutError(e);
  const msg = e.message || e.error || e.Message;
  const cause = e.cause != null ? errMessage(e.cause) : "";
  const primary = msg != null && msg !== e ? String(msg) : String(e);
  const usableCause = cause && cause !== "[object Object]" ? cause : "";
  const text = usableCause && usableCause !== primary && !primary.includes(usableCause) ? `${primary}: ${usableCause}` : primary;
  return localizeCutError(text);
}
