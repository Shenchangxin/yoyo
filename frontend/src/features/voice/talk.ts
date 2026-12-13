/**
 * 拥有：已经启动的本地听写和朗读怎么被会话、偶像通话拿去用。
 * 不拥有：模型的下载和启动。没启动时这里什么也不做，也不把模型拉起来。
 */
import { videoCall } from "../../lib/client";
import { captureOutcome, speakable, type CaptureMode } from "./talk-text";

export { assistantMarker, captureOutcome, replyAfter, speakable } from "./talk-text";
export type { CaptureMode, TalkItem } from "./talk-text";

/** RunningVoice 是一条已经 loaded 的语音链路。voice 是朗读的默认音色。 */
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
    return lanes;
  }).finally(() => {
    inflight = null;
  });
  return inflight;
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

/** speakLocal 用已经启动的朗读模型把一句话读出来，返回可播放的 data URL。文字先收成能念的一句。 */
export async function speakLocal(model: RunningVoice, text: string): Promise<string> {
  const input = speakable(text);
  if (!input) return "";
  const spoken = (await videoCall("localvoice.speak", { id: model.id, voice: model.voice || "", text: input })) as {
    audio_base64?: string;
    content_type?: string;
  };
  if (!spoken.audio_base64) return "";
  return `data:${spoken.content_type || "audio/wav"};base64,${spoken.audio_base64}`;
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

/** stopTalkAudio 停下正在播的那一句。 */
export function stopTalkAudio() {
  const playing = currentAudio;
  currentAudio = null;
  playing?.pause();
}

/** playTalk 播放 data URL。被 stopTalkAudio 停下时这一句也结束。 */
export function playTalk(url: string): Promise<void> {
  stopTalkAudio();
  if (!url) return Promise.resolve();
  return new Promise((resolve) => {
    const el = new Audio(url);
    currentAudio = el;
    const done = () => {
      if (currentAudio === el) currentAudio = null;
      resolve();
    };
    el.onended = done;
    el.onpause = done;
    el.onerror = done;
    void el.play().catch(done);
  });
}

function sleep(ms: number) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}
