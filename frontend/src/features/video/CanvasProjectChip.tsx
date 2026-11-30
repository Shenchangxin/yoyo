/**
 * 本文件拥有画布工程的选择菜单。不拥有画布编辑器。
 * 新建工程和绑定会话会改服务端；打开画布只改本地栏。
 */
import { useCallback, useEffect, useState } from "react";
import { Check, ChevronDown, LayoutGrid, Plus } from "lucide-react";
import { toast } from "../../lib/toast";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "../../components/ui/dropdown-menu";
import { cn } from "../../lib/utils";
import { useCopy } from "../../lib/i18n";
import { videoCall } from "../../lib/client";
import { bindCanvasSession, useCanvasHost } from "./canvas-host/session";
import { useUI } from "../../lib/store";

type CanvasSummary = { id: string; title?: string };

const ghost =
  "h-6 min-w-0 max-w-[9.5rem] gap-1 rounded-md border-transparent bg-transparent px-1.5 text-ui-caption font-medium text-muted hover:bg-lift hover:text-foreground disabled:pointer-events-none disabled:opacity-30 [&_svg]:size-3 [&_svg]:opacity-70";

/** CanvasProjectChip 列出画布工程，并能新建、选中或打开画布。props 的 disabled 传给触发按钮。 */
export function CanvasProjectChip(props: { disabled?: boolean }) {
  const copy = useCopy();
  const projectId = useCanvasHost(/** s 取出 projectId。 */ (s) => s.projectId);
  const title = useCanvasHost(/** s 取出 title。 */ (s) => s.title);
  const sessionId = useUI(/** s 取出 videoThreadId。 */ (s) => s.videoThreadId);
  const openVideoPane = useUI(/** s 取出 openVideoPane。 */ (s) => s.openVideoPane);
  const [list, setList] = useState<CanvasSummary[]>([]);

  /** 读取画布工程列表。 */
  const load = useCallback(async () => {
    const env = await videoCall("canvas.http", { method: "GET", path: "canvas-projects" });
    const projects = env?.data?.projects || env?.projects || [];
    setList(Array.isArray(projects) ? projects : []);
  }, []);

  useEffect(() => {
    void load().catch(() => {});
  }, [load]);

  const current = list.find(/** p 用 id 和当前工程比对。 */ (p) => p.id === projectId);
  const label = current?.title || (projectId ? title : copy.video.noCanvas);

  /** 新建一块画布；已有会话就绑上。 */
  async function createBoard() {
    try {
      const env = await videoCall("canvas.http", { method: "POST", path: "canvas-projects", body: { title: copy.video.canvas } });
      const project = env?.data?.project || env?.project;
      if (project?.id) {
        useCanvasHost.setState({ projectId: project.id, title: project.title || copy.video.canvas });
        if (sessionId) await bindCanvasSession(sessionId, project.id);
        await load();
      }
    } catch (e) {
      toast.error(String(e));
    }
  }

  /** 选中一块画布；已有会话就绑上。p 的 id 和 title 写进宿主，有会话就绑定。 */
  async function pick(p: CanvasSummary) {
    useCanvasHost.setState({ projectId: p.id, title: p.title || copy.video.canvas });
    if (sessionId) void bindCanvasSession(sessionId, p.id);
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button type="button" data-testid="canvas-project-chip" className={cn(ghost, "inline-flex items-center", projectId && "text-foreground")} disabled={props.disabled}>
          <LayoutGrid className="size-3 shrink-0" aria-hidden />
          <span className="truncate">{label}</span>
          <ChevronDown className="size-3 shrink-0 opacity-70" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" side="top" className="w-64">
        <DropdownMenuItem data-testid="canvas-open-board" onSelect={() => openVideoPane("canvas", { canvasFocus: projectId ? "editor" : "library" })}>
          <LayoutGrid className="size-3.5 shrink-0 opacity-70" aria-hidden />
          {copy.video.openCanvas}
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => void createBoard()}>
          <Plus className="size-3.5" />
          {copy.video.newCanvas}
        </DropdownMenuItem>
        {list.length ? <DropdownMenuSeparator /> : null}
        {list.length ? <DropdownMenuLabel>{copy.video.canvas}</DropdownMenuLabel> : null}
        {list.map(/** p 显示 title 或 id，id 和当前工程相同就打勾，点选时交给 pick。 */ (p) => (
          <DropdownMenuItem key={p.id} onSelect={() => void pick(p)}>
            <span className="min-w-0 flex-1 truncate">{p.title || p.id}</span>
            {p.id === projectId ? <Check className="size-3.5 shrink-0" /> : null}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
