/**
 * 拥有：视频工场里「现在画哪一个舞台」的唯一判定。把面板 pane 和短剧看板开关 videoBoard 折算成一个值。
 * 不拥有：这些状态怎么写入（在 store 里），也不拥有各舞台里的内容。
 */
import { isYingcePane, type VideoPane } from "./protocol";

/** VideoStage 是视频工场的舞台：短片台、任务历史、画布、画布旁的短剧看板，或没有对应舞台。 */
export type VideoStage = "studio" | "tasks" | "canvas" | "drama-board" | "none";

/**
 * videoStageOf 的优先级和原来 VideoWorkshop 的判断顺序一致：短片台最先，即使看板开着也是短片台；
 * 任务历史在看板关着时成台；看板打开是 drama-board；画布世界的面板（含剧集和画布）是 canvas；其余没有舞台。
 * pane 是当前面板，board 是短剧看板是否打开。
 */
export function videoStageOf(pane: VideoPane, board: boolean): VideoStage {
  if (pane === "studio") return "studio";
  if (pane === "tasks" && !board) return "tasks";
  if (board) return "drama-board";
  if (isYingcePane(pane)) return "canvas";
  return "none";
}
