/**
 * 拥有：把偶像的一句话交给她自己的朗读。本地模型启动时走本地，读音表仍然先生效。
 * 不拥有：通话里的轮流和插话。那里自己排队播放。
 */
import * as api from "../../lib/client";
import { str } from "../../lib/normalize";
import { localLanes, playTalk, primeAudio } from "../voice/talk";

/** playIdolSpeech 把这句话念出来。localOnly 为真时，没有启动的朗读模型就直接返回，不去碰云端语音。 */
export async function playIdolSpeech(idolId: string, text: string, opts?: { localOnly?: boolean }): Promise<boolean> {
  const line = text.trim();
  if (!idolId || !line) return false;
  primeAudio();
  if (opts?.localOnly) {
    const lanes = await localLanes();
    if (!lanes.tts) return false;
  }
  const out = await api.idolCall("speak", { idol_id: idolId, text: line });
  const audio = str(out?.audio);
  if (!audio) return false;
  await playTalk(`data:${str(out?.content_type) || "audio/wav"};base64,${audio}`);
  return true;
}
