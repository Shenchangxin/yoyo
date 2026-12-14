/**
 * 拥有：已经启动的本地听写和朗读怎么被会话、偶像通话拿去用。
 * 不拥有：模型的下载和启动。没启动时不把模型拉起来。云端语音只在调用方明确要、而且本地没在跑时才用。
 */
import { videoCall, voiceSpeak } from "../../lib/client";
import { captureOutcome, speakable, splitTtsChunks, type CaptureMode } from "./talk-text";

export { assistantMarker, captureOutcome, replyAfter, speakable } from "./talk-text";
export type { CaptureMode, TalkItem } from "./talk-text";

/** RunningVoice 是一条已经 loaded 的语音链路。voice 是用户选定的音色，没选过时是模型自带的。 */
export type RunningVoice = { id: string; voice?: string };

/** LocalLanes 是当前启动着的听写和朗读。没有启动的那条是空的。 */
export type LocalLanes = { speech?: RunningVoice; tts?: RunningVoice };

type VoiceModel = {
  id?: string;
  state?: string;
  default_voice?: string;
  voices?: { id?: string }[];
};

const CACHE_MS = 2000;
let primed = false;
let cache: { at: number; lanes: LocalLanes } | null = null;
let inflight: Promise<LocalLanes> | null = null;

/** localLanes 读已经启动的听写和朗读。force 为真时不吃两秒缓存。第一次才会问工具包目录，之后只读内存里的快照。 */
export function localLanes(force = false): Promise<LocalLanes> {
  if (!force && cache && Date.now() - cache.at < CACHE_MS) return Promise.resolve(cache.lanes);
  if (inflight) return inflight;
  const refresh = !primed;
  inflight = Promise.all([
    videoCall("localvoice.status", { kind: "speech", refresh }) as Promise<{ models?: VoiceModel[] }>,
    videoCall("localvoice.status", { kind: "tts", refresh }) as Promise<{ models?: VoiceModel[] }>,
  ]).then(([speech, tts]) => {
    primed = true;
    const lanes = { speech: runningOf(speech?.models), tts: runningOf(tts?.models) };
    cache = { at: Date.now(), lanes };
    publishTts(!!lanes.tts);
    return lanes;
  }).finally(() => {
    inflight = null;
  });
  return inflight;
}

/** rememberVoice 把这颗朗读模型的音色记下来。会话、偶像和简报之后都用它，重启也还在。 */
export async function rememberVoice(modelID: string, voice: string): Promise<void> {
  const id = modelID.trim();
  const tone = voice.trim();
  if (!id || !tone) return;
  await videoCall("localvoice.voice", { kind: "tts", id, voice: tone });
  if (cache?.lanes.tts?.id === id) {
    cache = { at: Date.now(), lanes: { ...cache.lanes, tts: { id, voice: tone } } };
  } else {
    cache = null;
  }
}

function runningOf(models: VoiceModel[] | undefined): RunningVoice | undefined {
  const model = (models || []).find((item) => item.state === "loaded" && item.id);
  if (!model?.id) return undefined;
  const voice = model.default_voice || model.voices?.find((item) => item.id)?.id || "";
  return voice ? { id: model.id, voice } : { id: model.id };
}

/** transcribeLocal 把 16 kHz wav 交给已经启动的听写模型。 */
export async function transcribeLocal(modelID: string, audio: string): Promise<string> {
  const heard = (await videoCall("localvoice.transcribe", { id: modelID, audio })) as { text?: string };
  return (heard.text || "").trim();
}

type Spoken = { audio_base64?: string; audio?: string; AudioBase64?: string; content_type?: string; contentType?: string };

function spokenAudio(spoken: Spoken): { audio: string; type: string } {
  const audio = spoken.audio_base64 || spoken.audio || spoken.AudioBase64 || "";
  const type = spoken.content_type || spoken.contentType || "audio/wav";
  return { audio, type };
}

/** speakLocal 用已经启动的朗读模型把一句话读出来，返回可播放的 data URL。文字先收成能念的一句。 */
export async function speakLocal(model: RunningVoice, text: string, voice?: string): Promise<string> {
  const input = speakable(text);
  if (!input) return "";
  return speakChunk(model, input, voice);
}

async function speakChunk(model: RunningVoice, text: string, voice?: string): Promise<string> {
  const spoken = (await videoCall("localvoice.speak", { id: model.id, voice: voice ?? model.voice ?? "", text })) as Spoken;
  const { audio, type } = spokenAudio(spoken);
  if (!audio) throw new Error("TOOL_FAILED");
  return `data:${type};base64,${audio}`;
}

let readGen = 0;

/** stopReading 停下正在读的回复，也停掉后面还没开口的句子。 */
export function stopReading() {
  readGen += 1;
  stopTalkAudio();
}

/**
 * readAloud 用已经启动的朗读模型把一段话读出来。
 * 长回复按句切开，上一句在播时下一句已经在合成。没启动时抛 VOICE_NOT_RUNNING，不会自己把模型拉起来。
 */
export async function readAloud(text: string, voice?: string, onPlay?: () => void): Promise<void> {
  const mine = ++readGen;
  stopTalkAudio();
  const input = speakable(text);
  if (!input) return;
  const lanes = await localLanes(true);
  if (mine !== readGen) return;
  if (!lanes.tts) throw new Error("VOICE_NOT_RUNNING");
  const chunks = splitTtsChunks(input);
  if (!chunks.length) return;
  let upcoming = speakChunk(lanes.tts, chunks[0], voice);
  let started = false;
  for (let i = 0; i < chunks.length; i++) {
    const url = await upcoming;
    if (mine !== readGen) return;
    const next = chunks[i + 1];
    upcoming = next ? speakChunk(lanes.tts, next, voice) : Promise.resolve("");
    if (url) {
      if (!started) {
        started = true;
        onPlay?.();
      }
      await playTalk(url);
    }
    if (mine !== readGen) return;
  }
}

/** missingVoice 表示本地和云端都没有能用的朗读，不是合成或播放失败。 */
export function missingVoice(err: unknown): boolean {
  const body = err && typeof err === "object" && "body" in err ? JSON.stringify((err as { body?: unknown }).body ?? "") : "";
  const msg = err instanceof Error ? `${err.message} ${body}` : `${String(err ?? "")} ${body}`;
  return /speech connection not configured|NO_TTS|empty speech/i.test(msg);
}

/** cloudClip 用已经接上的云端语音合成一句，返回可播放的 data URL。没接上时抛出能被 missingVoice 认出的错误。 */
export async function cloudClip(text: string): Promise<string> {
  const input = speakable(text);
  if (!input) throw new Error("NO_TTS");
  const spoken = await voiceSpeak(input);
  if (!spoken.audio) throw new Error("NO_TTS");
  const type = spoken.contentType || "audio/mpeg";
  return `data:${type};base64,${spoken.audio}`;
}

/** speakCloud 用云端语音按句合成并播放。stopReading 会把它停掉。 */
export async function speakCloud(text: string, onPlay?: () => void): Promise<void> {
  const input = speakable(text);
  if (!input) throw new Error("NO_TTS");
  const mine = readGen;
  const chunks = splitTtsChunks(input);
  let played = false;
  for (const chunk of chunks) {
    if (mine !== readGen) return;
    const url = await cloudClip(chunk);
    if (mine !== readGen) return;
    if (!played) {
      played = true;
      onPlay?.();
    }
    await playTalk(url);
  }
}

/** speakEither 先用正在跑的本地朗读。没有时才用云端，也不把本地模型拉起来。 */
export async function speakEither(text: string): Promise<void> {
  const lanes = await localLanes(true);
  if (lanes.tts) {
    await readAloud(text);
    return;
  }
  await speakCloud(text);
}

let ttsOn = false;
const ttsListeners = new Set<() => void>();
let ttsTimer = 0;

function publishTts(on: boolean) {
  if (on === ttsOn) return;
  ttsOn = on;
  ttsListeners.forEach((fn) => fn());
}

/** localTtsOn 表示已经有一颗朗读模型在跑。 */
export function localTtsOn(): boolean {
  return ttsOn;
}

/** subscribeLocalTts 在朗读模型启动或停下时通知。 */
export function subscribeLocalTts(fn: () => void): () => void {
  ttsListeners.add(fn);
  watchLocalTts();
  return () => ttsListeners.delete(fn);
}

function watchLocalTts() {
  if (ttsTimer || typeof window === "undefined") return;
  const look = () => {
    void localLanes(false).then((lanes) => publishTts(!!lanes.tts)).catch(() => undefined);
  };
  look();
  ttsTimer = window.setInterval(look, 3000);
}

const SPEECH_RMS = 0.02;
const ONSET_MS = 120;
const SILENCE_MS = 700;
const MAX_UTTERANCE_MS = 20000;
const MAX_WAIT_MS = 12000;

/** PrimedCapture 是在点击当下落好的麦克风和音频上下文。resume 必须发生在这次点击里，否则后面读到的音量一直是 0。 */
export type PrimedCapture = { stream: MediaStream; ctx: AudioContext };

/** primeCapture 在点击处理函数里同步要麦克风，并恢复音频上下文。拒绝麦克风时抛 NO_MIC。 */
export function primeCapture(): Promise<PrimedCapture> {
  if (!navigator.mediaDevices?.getUserMedia || typeof AudioContext === "undefined") {
    return Promise.reject(new Error("NO_MIC"));
  }
  const ctx = new AudioContext();
  void ctx.resume();
  return navigator.mediaDevices.getUserMedia({ audio: true }).then((stream) => {
    void ctx.resume();
    return { stream, ctx };
  });
}

/** recordUtterance 把已经打开的麦克风录成一句。finish 收束并保留录音，abort 丢掉。开口后停顿，或最长二十秒，也会收束。 */
export async function recordUtterance(primed: PrimedCapture, mode: () => CaptureMode): Promise<{ blob?: Blob; quiet?: boolean; cancelled?: boolean }> {
  const { stream, ctx } = primed;
  const chunks: Blob[] = [];
  let rec: MediaRecorder;
  try {
    const mime = preferredMime();
    rec = mime ? new MediaRecorder(stream, { mimeType: mime }) : new MediaRecorder(stream);
  } catch {
    releaseCapture(primed);
    return { cancelled: true };
  }
  rec.ondataavailable = (event) => {
    if (event.data.size) chunks.push(event.data);
  };
  const done = new Promise<void>((resolve) => {
    rec.onstop = () => resolve();
  });
  await ctx.resume().catch(() => undefined);
  const source = ctx.createMediaStreamSource(stream);
  const analyser = ctx.createAnalyser();
  analyser.fftSize = 512;
  source.connect(analyser);
  const data = new Uint8Array(analyser.fftSize);
  try {
    rec.start(200);
  } catch {
    rec.start();
  }
  const t0 = Date.now();
  let loud = 0;
  let heard = false;
  let heardAt = 0;
  let silence = 0;
  for (;;) {
    const now = mode();
    if (now === "abort" || now === "finish") break;
    if (ctx.state === "suspended") void ctx.resume();
    analyser.getByteTimeDomainData(data);
    let sum = 0;
    for (const value of data) {
      const x = (value - 128) / 128;
      sum += x * x;
    }
    const rms = Math.sqrt(sum / data.length);
    if (!heard) {
      loud = rms > SPEECH_RMS ? loud + 60 : 0;
      if (loud >= ONSET_MS) {
        heard = true;
        heardAt = Date.now();
      } else if (Date.now() - t0 > MAX_WAIT_MS) break;
    } else {
      silence = rms > SPEECH_RMS ? 0 : silence + 60;
      if (silence > SILENCE_MS || Date.now() - heardAt > MAX_UTTERANCE_MS) break;
    }
    await sleep(60);
  }
  if (rec.state === "recording") {
    if (typeof rec.requestData === "function") rec.requestData();
    rec.stop();
  }
  await done;
  const blob = new Blob(chunks, { type: rec.mimeType || "audio/webm" });
  releaseCapture(primed);
  const outcome = captureOutcome(mode(), heard, blob.size);
  if (outcome === "cancelled") return { cancelled: true };
  if (outcome === "quiet") return { quiet: true };
  return { blob };
}

function preferredMime(): string {
  if (typeof MediaRecorder === "undefined" || typeof MediaRecorder.isTypeSupported !== "function") return "";
  for (const mime of ["audio/webm;codecs=opus", "audio/webm", "audio/mp4"]) {
    if (MediaRecorder.isTypeSupported(mime)) return mime;
  }
  return "";
}

function releaseCapture(primed: PrimedCapture) {
  primed.stream.getTracks().forEach((track) => track.stop());
  void primed.ctx.close().catch(() => undefined);
}

/** wavBase64 把一段录音收成 16 kHz 单声道 wav 的 base64。听写 sidecar 认这个格式。 */
export async function wavBase64(blob: Blob): Promise<string> {
  const ctx = new AudioContext();
  let decoded: AudioBuffer;
  try {
    decoded = await ctx.decodeAudioData(await blob.arrayBuffer());
  } finally {
    await ctx.close();
  }
  const rate = 16000;
  const frames = Math.min(Math.ceil(decoded.duration * rate), rate * 30);
  const offline = new OfflineAudioContext(1, Math.max(frames, 1), rate);
  const source = offline.createBufferSource();
  source.buffer = decoded;
  source.connect(offline.destination);
  source.start();
  const rendered = await offline.startRendering();
  const pcm = rendered.getChannelData(0).slice(0, frames);
  return bytesToBase64(encodeWav(pcm, rate));
}

function encodeWav(samples: Float32Array, rate: number): Uint8Array {
  const bytes = new ArrayBuffer(44 + samples.length * 2);
  const view = new DataView(bytes);
  const write = (offset: number, value: string) => {
    for (let i = 0; i < value.length; i++) view.setUint8(offset + i, value.charCodeAt(i));
  };
  write(0, "RIFF");
  view.setUint32(4, 36 + samples.length * 2, true);
  write(8, "WAVE");
  write(12, "fmt ");
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, 1, true);
  view.setUint32(24, rate, true);
  view.setUint32(28, rate * 2, true);
  view.setUint16(32, 2, true);
  view.setUint16(34, 16, true);
  write(36, "data");
  view.setUint32(40, samples.length * 2, true);
  let offset = 44;
  for (let i = 0; i < samples.length; i++) {
    const sample = Math.max(-1, Math.min(1, samples[i] || 0));
    view.setInt16(offset, sample < 0 ? sample * 0x8000 : sample * 0x7fff, true);
    offset += 2;
  }
  return new Uint8Array(bytes);
}

function bytesToBase64(bytes: Uint8Array): string {
  let bin = "";
  const step = 0x8000;
  for (let i = 0; i < bytes.length; i += step) {
    bin += String.fromCharCode(...bytes.subarray(i, i + step));
  }
  return btoa(bin);
}

let currentAudio: HTMLAudioElement | null = null;
let sharedCtx: AudioContext | null = null;
let sourceNode: AudioBufferSourceNode | null = null;
let playGen = 0;
let outputOn = false;

/** talkActive 表示正在把一句朗读放出来。通话靠它把插话的音量门限抬高。 */
export function talkActive(): boolean {
  return outputOn;
}

/** primeAudio 要在点击里调用。这样后面合成回来时，声音上下文还是开着的。 */
export function primeAudio() {
  if (typeof AudioContext === "undefined") return;
  if (!sharedCtx || sharedCtx.state === "closed") sharedCtx = new AudioContext();
  void sharedCtx.resume();
}

if (typeof window !== "undefined") {
  window.addEventListener("pointerdown", () => primeAudio(), true);
}

/** stopTalkAudio 停下正在播的那一句。 */
export function stopTalkAudio() {
  playGen += 1;
  outputOn = false;
  const playing = currentAudio;
  currentAudio = null;
  playing?.pause();
  const node = sourceNode;
  sourceNode = null;
  if (node) {
    try { node.stop(); } catch { /* 已经停了 */ }
    try { node.disconnect(); } catch { /* 已经卸了 */ }
  }
}

/** playTalk 播放 data URL。phone 为真时收成听筒的频段。被 stopTalkAudio 停下时这一句也结束。 */
export function playTalk(url: string, opts?: { phone?: boolean }): Promise<void> {
  stopTalkAudio();
  const gen = playGen;
  if (!url) return Promise.resolve();
  outputOn = true;
  return playPrepared(url, gen, !!opts?.phone).finally(() => {
    if (playGen === gen) outputOn = false;
  });
}

async function playPrepared(url: string, gen: number, phone: boolean): Promise<void> {
  const bytes = bytesFromDataURL(url);
  if (bytes && sharedCtx) {
    try {
      await sharedCtx.resume();
    } catch {
      /* 接着试音频元素 */
    }
    if (gen !== playGen) return;
    if (sharedCtx.state === "running") {
      try {
        await playBuffer(bytes, gen, phone);
        return;
      } catch {
        if (gen !== playGen) return;
      }
    }
  }
  await playElement(url, gen);
}

/** 句首句尾各留一段静音。输出设备刚打开时会吃掉开头的字，模型也常把最后一个字切在缓冲末尾。 */
function withQuietEdges(ctx: AudioContext, audio: AudioBuffer): AudioBuffer {
  const lead = Math.round(audio.sampleRate * 0.12);
  const tail = Math.round(audio.sampleRate * 0.22);
  if (lead + tail <= 0) return audio;
  const out = ctx.createBuffer(audio.numberOfChannels, lead + audio.length + tail, audio.sampleRate);
  for (let channel = 0; channel < audio.numberOfChannels; channel++) {
    out.getChannelData(channel).set(audio.getChannelData(channel), lead);
  }
  return out;
}

async function playBuffer(bytes: Uint8Array, gen: number, phone: boolean): Promise<void> {
  const ctx = sharedCtx;
  if (!ctx) throw new Error("AUDIO_PLAYBACK");
  const audio = withQuietEdges(ctx, await ctx.decodeAudioData(copyBytes(bytes)));
  if (gen !== playGen) return;
  const node = ctx.createBufferSource();
  node.buffer = audio;
  let tail: AudioNode = node;
  if (phone) {
    const low = ctx.createBiquadFilter();
    low.type = "highpass";
    low.frequency.value = 300;
    const high = ctx.createBiquadFilter();
    high.type = "lowpass";
    high.frequency.value = 3400;
    node.connect(low);
    low.connect(high);
    tail = high;
  }
  tail.connect(ctx.destination);
  sourceNode = node;
  await new Promise<void>((resolve, reject) => {
    node.onended = () => {
      if (sourceNode === node) sourceNode = null;
      resolve();
    };
    try {
      node.start();
    } catch (err) {
      reject(err instanceof Error ? err : new Error("AUDIO_PLAYBACK"));
    }
  });
}

function playElement(url: string, gen: number): Promise<void> {
  const opened = objectURL(url);
  return new Promise((resolve, reject) => {
    const el = new Audio(opened.href);
    currentAudio = el;
    let settled = false;
    const finish = (err?: Error) => {
      if (settled) return;
      settled = true;
      opened.release();
      if (currentAudio === el) currentAudio = null;
      if (err && gen === playGen) reject(err);
      else resolve();
    };
    el.onended = () => finish();
    el.onpause = () => finish();
    el.onerror = () => finish(new Error("AUDIO_PLAYBACK"));
    void el.play().catch((err: unknown) => {
      finish(err instanceof Error ? err : new Error("AUDIO_PLAYBACK"));
    });
  });
}

function copyBytes(bytes: Uint8Array): ArrayBuffer {
  const copy = new ArrayBuffer(bytes.byteLength);
  new Uint8Array(copy).set(bytes);
  return copy;
}

function bytesFromDataURL(url: string): Uint8Array | null {
  const match = /^data:[^;,]*;base64,([\s\S]*)$/.exec(url);
  if (!match) return null;
  try {
    const bin = atob(match[1]);
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
    return bytes;
  } catch {
    return null;
  }
}

function objectURL(url: string): { href: string; release: () => void } {
  const bytes = bytesFromDataURL(url);
  if (!bytes) return { href: url, release: () => undefined };
  const type = /^data:([^;,]+)/.exec(url)?.[1] || "audio/wav";
  const href = URL.createObjectURL(new Blob([copyBytes(bytes)], { type }));
  return { href, release: () => URL.revokeObjectURL(href) };
}

function sleep(ms: number) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}
