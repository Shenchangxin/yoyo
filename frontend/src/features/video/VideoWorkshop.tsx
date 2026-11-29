/**
 * 本文件拥有视频工场按当前栏投影短片、任务、画布或短剧看板。
 * 不拥有这些栏里的数据。它自己不请求服务端；没有对应栏时只提供回到创作的按钮。
 */
import { PenLine } from "lucide-react";
import { Button } from "../../components/ui/button";
import { EmptyState } from "../../components/ui/empty-state";
import { useCopy } from "../../lib/i18n";
import { useUI } from "../../lib/store";
import type { VideoProject } from "../../lib/protocol";
import { videoStageOf } from "../../lib/video-stage";
import { CanvasStudio } from "./CanvasStudio";
import { DramaStudio } from "./DramaStudio";
import { StudioWorkbench } from "./StudioWorkbench";
import { VideoHistory } from "./VideoHistory";
import { useStudioSelection } from "./workshop-store";

/** VideoWorkshop 按栏挂上短片工作台、任务历史、画布，或画布旁边的短剧看板。props 的 sessionId、onNeedSession、onClose、projects、onOpenProject、onRefreshHistory 交给短片台；任务栏再用 canvasProjectId、dramaId、onOpenCut；画布和短剧看板也接上 sessionId 和 onNeedSession。 */
export function VideoWorkshop(props: {
  sessionId?: string;
  onNeedSession: () => void | Promise<string | void>;
  onClose?: () => void;
  projects?: VideoProject[];
  canvasProjectId?: string;
  dramaId?: string;
  onOpenProject?: (p: VideoProject) => void;
  onOpenCut?: (id: string) => void;
  onRefreshHistory?: () => void;
}) {
  const copy = useCopy();
  const pane = useUI(/** s 取出 videoPane。 */ (s) => s.videoPane);
  const videoBoard = useUI(/** s 取出 videoBoard。 */ (s) => s.videoBoard);
  const setVideoBoard = useUI(/** s 取出 setVideoBoard。 */ (s) => s.setVideoBoard);
  const studioId = useStudioSelection(/** s 取出 studioId。 */ (s) => s.studioId);
  const showBoard = videoBoard;
  // 画哪个舞台只由这一处折算，下面的分支只认 stage，不再自己拼 pane 和看板开关。
  const stage = videoStageOf(pane, videoBoard);

  return (
    <div
      className="@container flex h-full min-h-0 flex-col"
      data-testid="video-workshop"
      data-pane={showBoard ? "drama-board" : pane}
    >
      {stage === "studio" ? (
        <StudioWorkbench
          sessionId={props.sessionId}
          projects={props.projects}
          onNeedSession={props.onNeedSession}
          onOpenProject={props.onOpenProject}
          onRefreshHistory={props.onRefreshHistory}
          onClose={props.onClose}
        />
      ) : stage === "tasks" ? (
        <div className="flex h-full min-h-0 flex-col" data-testid="canvas-studio-shell" data-pane="tasks">
          <VideoHistory
            projects={props.projects || []}
            canvasProjectId={props.canvasProjectId}
            dramaId={props.dramaId}
            studioId={studioId}
            sessionId={props.sessionId}
            onOpenProject={props.onOpenProject}
            onOpenCut={props.onOpenCut}
            onRefresh={props.onRefreshHistory}
          />
        </div>
      ) : stage === "canvas" || stage === "drama-board" ? (
        <div
          className={showBoard ? "drama-desk" : "flex h-full min-h-0 flex-col"}
          data-testid={showBoard ? "drama-desk" : undefined}
        >
          <div className={showBoard ? "drama-desk-chat" : "flex min-h-0 flex-1 flex-col overflow-hidden"}>
            <CanvasStudio sessionId={props.sessionId} onNeedSession={props.onNeedSession} onClose={props.onClose} />
          </div>
          {showBoard ? (
            <div className="drama-desk-board">
              <DramaStudio sessionId={props.sessionId} onNeedSession={props.onNeedSession} onClose={() => setVideoBoard(false)} />
            </div>
          ) : null}
        </div>
      ) : (
        <EmptyState
          icon={<PenLine className="size-5" />}
          title={copy.video.workshopUnavailable}
          body={copy.video.workshopUnavailableHint}
          action={
            <Button size="sm" variant="lift" onClick={() => useUI.getState().openVideoPane("create")}>
              {copy.video.workshopBackCreate}
            </Button>
          }
        />
      )}
    </div>
  );
}
