/** 拥有偶像侧栏：编辑、记忆、礼物、设定、统计、圈子和旧会话。不拥有主会话列表。保存、删除、抽卡、送礼和圈子会改服务端状态。 */
import { useEffect, useId, useState } from "react";
import { toast } from "../../lib/toast";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "../../components/ui/select";
import { ModuleInspector } from "../shell/module-chrome";
import * as api from "../../lib/client";
import { useCopy } from "../../lib/i18n";
import { asArray, num, str } from "../../lib/normalize";
import {
  achievementLabel,
  blankIdol,
  clock,
  idolError,
  imageURL,
  whenLabel,
  type Circle,
  type Conversation,
  type Idol,
  type Lore,
} from "./model";
import { presetByID, presetsOf, voicesFor, type ServiceVoice } from "./service-presets";

/** IdolPanelKind 是侧栏的七种内容。 */
export type IdolPanelKind = "edit" | "memories" | "gifts" | "lore" | "stats" | "circles" | "history";

const titles: Record<IdolPanelKind, keyof ReturnType<typeof useCopy>["idol"]> = {
  edit: "edit",
  memories: "memories",
  gifts: "gifts",
  lore: "lore",
  stats: "stats",
  circles: "circlesTitle",
  history: "pastTitle",
};

/** IdolPanel 按种类挂上对应的侧栏内容。props 读取 kind、onClose、idol、names、onChanged、onSave 等，展开到 Editor。 */
export function IdolPanel(props: {
  kind: IdolPanelKind;
  idol: Idol | null;
  idols: Idol[];
  circles: Circle[];
  lore: Lore[];
  draft: Idol;
  history: { current: Conversation | null; past: Conversation[] };
  viewing: string;
  names: Record<string, string>;
  onDraft: (i: Idol) => void;
  onClose: () => void;
  onSave: (i: Idol) => void;
  onDelete: (id: string) => void;
  onView: (id: string) => void;
  onDeleteChat: (id: string) => void;
  onChanged: () => void;
  saving: boolean;
}) {
  const c = useCopy().idol;
  const title = c[titles[props.kind]] as string;
  return (
    <ModuleInspector title={title} closeLabel={c.close} onClose={props.onClose} width={420} overlay>
      <>
        {props.kind === "edit" ? <Editor {...props} /> : null}
        {props.kind === "memories" ? <Memories idol={props.idol} names={props.names} onChanged={props.onChanged} /> : null}
        {props.kind === "gifts" ? <Gifts idol={props.idol} onChanged={props.onChanged} onSave={props.onSave} /> : null}
        {props.kind === "lore" ? <LorePanel idol={props.idol} lore={props.lore} onChanged={props.onChanged} /> : null}
        {props.kind === "stats" ? <Stats names={props.names} idol={props.idol} /> : null}
        {props.kind === "circles" ? <Circles {...props} /> : null}
        {props.kind === "history" ? <HistoryList {...props} /> : null}
      </>
    </ModuleInspector>
  );
}

/** 编辑一位偶像的档案、声线、圈子和肖像。props 读取 draft、circles、saving、idol，调用 onDraft，调用 onSave，调用 onDelete。 */
function Editor(props: {
  idol: Idol | null;
  circles: Circle[];
  draft: Idol;
  onDraft: (i: Idol) => void;
  onSave: (i: Idol) => void;
  onDelete: (id: string) => void;
  saving: boolean;
}) {
  const c = useCopy().idol;
  const i = props.draft;
  /** 把改动写回草稿。patch 展开传递。 */
  const set = (patch: Partial<Idol>) => props.onDraft({ ...i, ...patch });
  const [profiles, setProfiles] = useState<{ id: string; name: string }[]>([]);
  const [voices, setVoices] = useState<ServiceVoice[]>([]);
  const [preview, setPreview] = useState("");
  const [askDelete, setAskDelete] = useState(false);
  useEffect(() => {
    void api.idolCall("profiles").then((rows) => {
      setProfiles(asArray(rows).map((p: any) => ({ id: str(p.id), name: str(p.name) })).filter((p) => p.id));
    }).catch(() => {});
    void api.idolCall("settings_get").then((v) => {
      const presets = presetsOf(v?.presets);
      const provider = str(v?.speech_provider);
      const id = provider || str(v?.fallback?.speech_preset);
      const model = provider ? str(v?.speech_model) : str(v?.fallback?.speech_model);
      setVoices(voicesFor(presetByID(presets, id, "speech"), model));
    }).catch(() => {});
  }, []);
  useEffect(() => {
    if (!i.portrait) { setPreview(""); return; }
    let stop = false;
    void api.idolCall("blob", { id: i.portrait }).then((o) => {
      const data = str(o?.data);
      if (!stop && data) setPreview(imageURL(data));
    }).catch(() => {});
    return () => { stop = true; };
  }, [i.portrait]);
  return (
    <div className="flex flex-col gap-3">
      <p className="text-ui-footnote leading-relaxed text-muted">{c.editorHint}</p>
      <Field label={c.name} value={i.name} onChange={(name) => set({ name })} />
      <Field label={c.intro} value={i.intro} onChange={(intro) => set({ intro })} />
      <Area label={c.sheet} value={i.sheet} onChange={(sheet) => set({ sheet })} />
      <Area label={c.facts} value={i.facts} onChange={(facts) => set({ facts })} />
      <Area label={c.readings} value={i.readings} onChange={(readings) => set({ readings })} />
      <div className="grid grid-cols-2 gap-2">
        <Lang label={c.spoken} value={i.spoken_lang} onChange={(spoken_lang) => set({ spoken_lang })} />
        <Lang label={c.subtitle} value={i.subtitle_lang} onChange={(subtitle_lang) => set({ subtitle_lang })} />
      </div>
      <label className="block text-ui-footnote text-muted">
        {c.color}
        <span className="mt-1 flex items-center gap-2">
          <input type="color" value={/^#[0-9a-fA-F]{6}$/.test(i.color) ? i.color : "#c47b8a"} onChange={(e) => set({ color: e.target.value })} />
          <Input className="h-8" value={i.color} onChange={(e) => set({ color: e.target.value })} />
        </span>
      </label>
      {voices.length > 0 ? (
        <Pick label={c.voice} value={i.voice_id} emptyLabel={c.voiceDefault} options={voices.map((v) => ({ id: v.id, label: v.label }))} onChange={(voice_id) => set({ voice_id })} />
      ) : <Field label={c.voice} value={i.voice_id} onChange={(voice_id) => set({ voice_id })} />}
      <Pick label={c.circle} value={i.circle_id} emptyLabel={c.noCircle} options={props.circles.map((cir) => ({ id: cir.id, label: cir.name }))} onChange={(circle_id) => set({ circle_id })} />
      <Pick label={c.workProfile} value={i.work_profile_id} emptyLabel={c.profileDefault} options={profiles.map((p) => ({ id: p.id, label: p.name }))} onChange={(work_profile_id) => set({ work_profile_id })} />
      <label className="flex items-center gap-2 text-ui-footnote text-muted">
        <input type="checkbox" checked={i.work_enabled} onChange={(e) => set({ work_enabled: e.target.checked })} />
        {c.work}
      </label>
      <label className="flex items-center gap-2 text-ui-footnote text-muted">
        <input type="checkbox" checked={i.hidden} onChange={(e) => set({ hidden: e.target.checked })} />
        {c.hidden}
      </label>
      <label className="text-ui-footnote text-muted">
        {c.portrait}
        {preview ? <img alt="" src={preview} className="mt-2 size-20 rounded-full object-cover" /> : null}
        <input className="mt-1 block text-ui-footnote" type="file" accept="image/*" onChange={(e) => {
          const file = e.target.files?.[0];
          e.target.value = "";
          if (!file) return;
          void shrinkPortrait(file)
            .then((data) => api.idolCall("save_blob", { data }))
            .then((out) => set({ portrait: str(out?.id) }))
            .catch((err) => toast.error(/too large|decode|image/i.test(String(err?.message || err)) ? c.portraitTooBig : idolError(err, c)));
        }} />
      </label>
      <Button disabled={props.saving || !i.name.trim()} onClick={() => props.onSave(i)}>{c.save}</Button>
      {props.idol?.id ? (
        askDelete ? (
          <div className="rounded-xl border border-border p-3 text-ui-footnote">
            <p className="text-muted">{c.deleteIdolBody}</p>
            <div className="mt-2 flex gap-2">
              <Button size="sm" variant="danger" onClick={() => props.onDelete(props.idol!.id)}>{c.deleteIdol}</Button>
              <Button size="sm" variant="lift" onClick={() => setAskDelete(false)}>{c.cancel}</Button>
            </div>
          </div>
        ) : <Button variant="danger" onClick={() => setAskDelete(true)}>{c.deleteIdol}</Button>
      ) : null}
    </div>
  );
}

/** 列出并删除这位的记忆。props 读取 idol、names，调用 onChanged。 */
function Memories(props: { idol: Idol | null; names: Record<string, string>; onChanged: () => void }) {
  const c = useCopy().idol;
  const [rows, setRows] = useState<any[]>([]);
  const [proposals, setProposals] = useState<any[]>([]);
  /** 拉取这位的记忆和还没点头的提案。 */
  async function load() {
    if (!props.idol) return;
    const m = await api.idolCall("memories", { idol_id: props.idol.id });
    setRows(asArray(m?.memories));
    setProposals(asArray(m?.proposals));
  }
  useEffect(() => { void load().catch((e) => toast.error(idolError(e, c))); }, [props.idol?.id]);
  if (!props.idol) return <p className="text-ui-body text-muted">{c.empty}</p>;
  if (!rows.length && !proposals.length) return <p className="text-ui-body text-muted">{c.memoryEmpty}</p>;
  return (
    <ul className="space-y-2">
      {proposals.map((p) => (
        <li key={str(p.id)} className="rounded-xl border border-border px-3 py-2 text-ui-body">
          <p>{str(p.text)}</p>
          {[str(p.scope), str(p.from), str(p.until)].filter(Boolean).length ? (
            <p className="mt-1 text-ui-caption text-muted">{[str(p.scope), str(p.from), str(p.until)].filter(Boolean).join(" · ")}</p>
          ) : null}
          <div className="mt-1 flex justify-end gap-2 text-ui-caption">
            <button type="button" onClick={() => void api.idolCall("refuse_proposal", { id: p.id }).then(() => load())}>{c.proposalSkip}</button>
            <button type="button" onClick={() => void api.idolCall("accept_proposal", { id: p.id }).then(() => { props.onChanged(); return load(); })}>{c.proposalKeep}</button>
          </div>
        </li>
      ))}
      {rows.map((m) => {
        const from = str(m.source_idol);
        const shared = from && from !== props.idol?.id;
        return (
          <li key={str(m.id)} className="rounded-xl border border-border px-3 py-2 text-ui-body">
            <p className={m.superseded_by ? "text-muted line-through" : ""}>{str(m.text)}</p>
            <div className="mt-1 flex items-center justify-between gap-2 text-ui-caption text-muted">
              <span>{shared ? c.memoryFrom.replace("{name}", props.names[from] || from) : ""} {clock(str(m.at))}</span>
              <button type="button" onClick={() => void api.idolCall("delete_memory", { id: m.id }).then(() => { props.onChanged(); return load(); })}>{c.deleteMemory}</button>
            </div>
          </li>
        );
      })}
    </ul>
  );
}

/** 抽卡、送礼、重置，并标记喜欢的礼物。props 读取 idol，调用 onChanged，调用 onSave。 */
function Gifts(props: { idol: Idol | null; onChanged: () => void; onSave: (i: Idol) => void }) {
  const c = useCopy().idol;
  const [gifts, setGifts] = useState<any>(null);
  const [note, setNote] = useState("");
  /** 拉取礼物目录和持有数。 */
  async function load() {
    setGifts(await api.idolCall("gifts"));
  }
  useEffect(() => { void load().catch((e) => toast.error(idolError(e, c))); }, []);
  /** 执行抽卡、送礼或重置，再刷新目录。送礼之后她会当场回应一次，回应写进对话。 */
  async function act(op: string, extra?: Record<string, unknown>) {
    setNote("");
    try {
      const res = await api.idolCall(op, extra);
      if (op === "draw") setNote(res?.reset_card ? c.drewReset : c.drawn.replace("{name}", str(res?.gift?.name || "")));
      if (op === "give") {
        props.onChanged();
        const idolId = str(extra?.idol_id);
        setNote(c.reacting);
        void api.idolCall("react", { idol_id: idolId })
          .catch(() => null)
          .then(() => {
            setNote(c.giftSent);
            props.onChanged();
          });
      }
      if (op === "reset") setNote(c.reset);
      await load();
    } catch (e) {
      toast.error(idolError(e, c));
    }
  }
  const liked = new Set(props.idol?.liked_gifts || []);
  return (
    <div className="space-y-3 text-ui-body">
      <div className="flex flex-wrap items-center gap-2">
        <span>{c.draws}: {gifts?.draws ?? 0}</span>
        <Button size="sm" variant="lift" onClick={() => void act("draw")}>{c.draw}</Button>
        <Button size="sm" variant="lift" onClick={() => void act("reset")}>{c.reset} · {gifts?.reset_cards ?? 0}</Button>
      </div>
      {note ? <p className="text-ui-footnote text-muted">{note}</p> : null}
      <div className="grid grid-cols-2 gap-2">
        {asArray(gifts?.catalog).map((g: any) => {
          const held = num(asArray(gifts?.inventory).find((s: any) => s.gift_id === g.id)?.count, 0);
          const love = liked.has(g.id);
          return (
            <div key={g.id} className="rounded-xl border border-border p-3">
              <div className="font-medium">{g.name}</div>
              <div className="mt-1 text-ui-caption text-muted">{(c.rarity as any)[g.rarity] || g.rarity} · {c.held} {held}</div>
              <div className="mt-2 flex gap-1">
                <Button size="sm" variant="lift" disabled={!held || !props.idol} onClick={() => void act("give", { idol_id: props.idol?.id, gift_id: g.id })}>{c.give}</Button>
                {props.idol ? (
                  <Button size="sm" variant={love ? "default" : "ghost"} onClick={() => {
                    const next = love ? props.idol!.liked_gifts.filter((id) => id !== g.id) : [...props.idol!.liked_gifts, g.id];
                    props.onSave({ ...props.idol!, liked_gifts: next });
                  }}>{love ? c.liked : c.likedMark}</Button>
                ) : null}
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}

/** 列出、添加和删除这位的设定。props 读取 lore、idol、onChanged，调用 onChanged。 */
function LorePanel(props: { idol: Idol | null; lore: Lore[]; onChanged: () => void }) {
  const c = useCopy().idol;
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const rows = props.lore.filter((d) => d.idol_id === props.idol?.id);
  if (!props.idol) return <p className="text-ui-body text-muted">{c.empty}</p>;
  return (
    <div className="space-y-3">
      {rows.map((d) => (
        <article key={d.id} className="rounded-xl border border-border p-3">
          <div className="text-ui-body font-medium">{d.title}</div>
          <p className="mt-1 whitespace-pre-wrap text-ui-footnote text-muted">{d.body}</p>
          <Button size="sm" variant="ghost" className="mt-2 text-danger hover:text-danger" onClick={() => void api.idolCall("delete_lore", { id: d.id }).then(props.onChanged)}>{c.delete}</Button>
        </article>
      ))}
      <Input value={title} placeholder={c.loreTitle} onChange={(e) => setTitle(e.target.value)} />
      <textarea className="min-h-24 w-full resize-y rounded-lg border border-border bg-background px-2.5 py-2 text-ui-body leading-[1.5] text-foreground outline-none transition-[border-color,box-shadow] duration-[var(--duration-fast)] placeholder:text-muted focus-visible:border-accent/45 focus-visible:ring-2 focus-visible:ring-accent/20" value={body} placeholder={c.loreBody} onChange={(e) => setBody(e.target.value)} />
      <Button size="sm" disabled={!title.trim() && !body.trim()} onClick={() => void api.idolCall("save_lore", { idol_id: props.idol!.id, title, body }).then(() => { setTitle(""); setBody(""); props.onChanged(); })}>{c.addLore}</Button>
    </div>
  );
}

/** 投影今日任务、累计和成就。props 读取 names。 */
function Stats(props: { names: Record<string, string>; idol: Idol | null }) {
  const c = useCopy().idol;
  const [stats, setStats] = useState<any>(null);
  useEffect(() => { void api.idolCall("stats").then(setStats).catch((e) => toast.error(idolError(e, c))); }, []);
  if (!stats) return <p className="text-ui-body text-muted">{c.loading}</p>;
  const tasks = stats.tasks || {};
  const ach = asArray(stats.achievements).map((id) => achievementLabel(str(id), props.names, c.ach as unknown as Record<string, string>, c.achClose, c.achIntimate));
  return (
    <div className="space-y-4 text-ui-body">
      <section>
        <h3 className="mb-2 text-ui-footnote text-muted">{c.today}</h3>
        <ul className="space-y-1">
          <li>{tasks.talk ? "✓" : "·"} {c.taskTalk}</li>
          <li>{tasks.call ? "✓" : "·"} {c.taskCall}</li>
          <li>{tasks.gift ? "✓" : "·"} {c.taskGift}</li>
        </ul>
      </section>
      <section>
        <h3 className="mb-2 text-ui-footnote text-muted">{c.statsAll}</h3>
        <div className="grid grid-cols-2 gap-2">
          <Stat label={c.turns} value={stats.turns} />
          <Stat label={c.callTime} value={`${duration(num(stats.call_sec, 0))} · ${num(stats.calls, 0)}`} />
          <Stat label={c.giftsGiven} value={stats.gifts} />
          <Stat label={c.memories} value={stats.memories} />
          <Stat label={c.draws} value={stats.draws_left} />
          <Stat label={c.reset} value={stats.reset_cards} />
        </div>
      </section>
      <section>
        <h3 className="mb-2 text-ui-footnote text-muted">{c.achievements}</h3>
        {ach.length ? <ul className="space-y-1">{ach.map((a) => <li key={a}>{a}</li>)}</ul> : <p className="text-muted">—</p>}
      </section>
    </div>
  );
}

/** 画一格统计数字。props 读取 label、value。 */
function Stat(props: { label: string; value: string | number }) {
  return (
    <div className="rounded-xl bg-lift px-3 py-2">
      <div className="text-ui-caption text-muted">{props.label}</div>
      <div className="tabular-nums">{props.value ?? "—"}</div>
    </div>
  );
}

/** 管理圈子：新建、改名、加入和删除。props 读取 circles、idols、idol、onChanged，调用 onChanged，调用 onSave。 */
function Circles(props: {
  circles: Circle[];
  idols: Idol[];
  idol: Idol | null;
  onSave: (i: Idol) => void;
  onChanged: () => void;
}) {
  const c = useCopy().idol;
  const [name, setName] = useState("");
  const [renaming, setRenaming] = useState("");
  const [rename, setRename] = useState("");
  /** 保存一个圈子的名字。id 写入字段 id。next 去掉首尾空白后，为假时走另一支，写入字段 name。 */
  async function saveCircle(id: string, next: string) {
    const trimmed = next.trim();
    if (!trimmed) return;
    await api.idolCall("save_circle", { id, name: trimmed });
    setName("");
    setRenaming("");
    props.onChanged();
  }
  return (
    <div className="space-y-3 text-ui-body">
      <p className="leading-relaxed text-muted">{c.circleHint}</p>
      {props.circles.length === 0 ? <p className="text-muted">{c.circleEmpty}</p> : null}
      {props.circles.map((cir) => {
        const members = props.idols.filter((i) => i.circle_id === cir.id && !i.hidden);
        const here = props.idol?.circle_id === cir.id;
        return (
          <article key={cir.id} className="rounded-xl border border-border p-3">
            {renaming === cir.id ? (
              <form className="flex gap-2" onSubmit={(e) => { e.preventDefault(); void saveCircle(cir.id, rename); }}>
                <Input className="h-8" value={rename} onChange={(e) => setRename(e.target.value)} />
                <Button size="sm" type="submit">{c.save}</Button>
              </form>
            ) : <div className="font-medium">{cir.name}</div>}
            <p className="mt-1 text-ui-footnote text-muted">{c.members.replace("{n}", String(members.length))}{members.length ? ` · ${members.map((m) => m.name).join("、")}` : ""}</p>
            <div className="mt-2 flex flex-wrap gap-1">
              {props.idol ? (
                <Button size="sm" variant={here ? "default" : "lift"} onClick={() => props.onSave({ ...props.idol!, circle_id: here ? "" : cir.id })}>
                  {here ? c.circleLeave : c.circleJoin}
                </Button>
              ) : null}
              <Button size="sm" variant="ghost" onClick={() => { setRenaming(cir.id); setRename(cir.name); }}>{c.circleRename}</Button>
              <Button size="sm" variant="ghost" onClick={() => void api.idolCall("delete_circle", { id: cir.id }).then(props.onChanged)}>{c.circleDelete}</Button>
            </div>
          </article>
        );
      })}
      <form className="flex items-center gap-2" onSubmit={(e) => { e.preventDefault(); void saveCircle("", name); }}>
        <div className="min-w-0 flex-1">
          <Input className="h-8" value={name} placeholder={c.circleNamePh} onChange={(e) => setName(e.target.value)} />
        </div>
        <Button size="sm" type="submit" className="shrink-0 whitespace-nowrap" disabled={!name.trim()}>{c.createCircle}</Button>
      </form>
    </div>
  );
}

/** 列出过去的会话，打开或删除。props 读取 history、viewing，调用 onView，调用 onClose，调用 onDeleteChat。 */
function HistoryList(props: {
  history: { current: Conversation | null; past: Conversation[] };
  viewing: string;
  onView: (id: string) => void;
  onDeleteChat: (id: string) => void;
  onClose: () => void;
}) {
  const c = useCopy().idol;
  const rows = props.history.past;
  if (!rows.length) return <p className="text-ui-body text-muted">{c.pastEmpty}</p>;
  return (
    <ul className="space-y-2">
      {rows.map((p) => (
        <li key={p.id} className="rounded-xl border border-border p-3">
          <button type="button" className="block w-full text-left" onClick={() => { props.onView(p.id); props.onClose(); }}>
            <div className="text-ui-body font-medium">{p.title || whenLabel(p.created_at)}</div>
            <div className="text-ui-caption text-muted">{whenLabel(p.created_at)} · {p.records.length}</div>
          </button>
          <Button size="sm" variant="ghost" className="mt-2 text-danger hover:text-danger" onClick={() => props.onDeleteChat(p.id)}>{c.deleteChat}</Button>
          {props.viewing === p.id ? <div className="mt-1 text-ui-caption text-muted">{c.readOnly}</div> : null}
        </li>
      ))}
    </ul>
  );
}

/** 画一行单行输入。props 读取 label、value，调用 onChange。 */
function Field(props: { label: string; value: string; onChange: (v: string) => void }) {
  return (
    <label className="block text-ui-footnote text-muted">
      {props.label}
      <Input className="mt-1 h-8" value={props.value} onChange={(e) => props.onChange(e.target.value)} />
    </label>
  );
}

/** 画一块多行输入。props 读取 label、value，调用 onChange。 */
function Area(props: { label: string; value: string; onChange: (v: string) => void }) {
  return (
    <label className="block text-ui-footnote text-muted">
      {props.label}
      <textarea className="mt-1 min-h-20 w-full resize-y rounded-lg border border-border bg-background px-2.5 py-2 text-ui-body leading-[1.5] text-foreground outline-none transition-[border-color,box-shadow] duration-[var(--duration-fast)] placeholder:text-muted focus-visible:border-accent/45 focus-visible:ring-2 focus-visible:ring-accent/20" value={props.value} onChange={(e) => props.onChange(e.target.value)} />
    </label>
  );
}

/** 画语言选择，并保留不在固定列表里的当前值。props 读取 value、label，调用 onChange。 */
function Lang(props: { label: string; value: string; onChange: (v: string) => void }) {
  const labelId = useId();
  const names: Record<string, string> = { zh: "中文", en: "English", ja: "日本語" };
  const options = Object.keys(names);
  const extra = props.value && !options.includes(props.value) ? [props.value] : [];
  return (
    <div className="block text-ui-footnote text-muted">
      <span id={labelId}>{props.label}</span>
      <Select value={props.value || undefined} onValueChange={props.onChange}>
        <SelectTrigger aria-labelledby={labelId} className="mt-1 w-full">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {[...options, ...extra].map((o) => <SelectItem key={o} value={o}>{names[o] || o}</SelectItem>)}
        </SelectContent>
      </Select>
    </div>
  );
}

/** Pick 是带标签的下拉。emptyLabel 有值时多一项「空值」，对外仍用空字符串，内部换成占位值，因为 Select 不接受空字符串。props 读取 label、value、options、emptyLabel，调用 onChange。 */
function Pick(props: {
  label: string;
  value: string;
  options: { id: string; label: string }[];
  emptyLabel?: string;
  onChange: (v: string) => void;
}) {
  const labelId = useId();
  const NONE = "__none__";
  const known = props.options.some((o) => o.id === props.value);
  const extra = props.value && !known ? [{ id: props.value, label: props.value }] : [];
  return (
    <div className="block text-ui-footnote text-muted">
      <span id={labelId}>{props.label}</span>
      <Select value={props.value || (props.emptyLabel ? NONE : undefined)} onValueChange={(v) => props.onChange(v === NONE ? "" : v)}>
        <SelectTrigger aria-labelledby={labelId} className="mt-1 w-full">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {props.emptyLabel ? <SelectItem value={NONE}>{props.emptyLabel}</SelectItem> : null}
          {[...props.options, ...extra].map((o) => <SelectItem key={o.id} value={o.id}>{o.label}</SelectItem>)}
        </SelectContent>
      </Select>
    </div>
  );
}

/** emptyDraft 交回一份空白偶像草稿。 */
export function emptyDraft() {
  return blankIdol();
}

/** duration 把秒数写成 时:分:秒，不到一小时写成 分:秒。 */
function duration(sec: number): string {
  const s = Math.max(0, Math.floor(sec));
  const h = Math.floor(s / 3600);
  const mm = String(Math.floor((s % 3600) / 60)).padStart(2, "0");
  const ss = String(s % 60).padStart(2, "0");
  return h > 0 ? `${h}:${mm}:${ss}` : `${mm}:${ss}`;
}

/** shrinkPortrait 在本地把头像缩到长边 768 像素，存成 WebP（保留透明），手机照片也不会超过上传上限。读不出的图原样交出去，由服务端判断。 */
function shrinkPortrait(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(reader.error);
    reader.onload = () => {
      const raw = String(reader.result || "");
      const img = new Image();
      img.onerror = () => resolve(raw);
      img.onload = () => {
        const side = 768;
        const scale = Math.min(1, side / Math.max(img.naturalWidth, img.naturalHeight));
        if (scale === 1 && file.size <= 512 * 1024) {
          resolve(raw);
          return;
        }
        const canvas = document.createElement("canvas");
        canvas.width = Math.max(1, Math.round(img.naturalWidth * scale));
        canvas.height = Math.max(1, Math.round(img.naturalHeight * scale));
        const ctx = canvas.getContext("2d");
        if (!ctx) {
          resolve(raw);
          return;
        }
        ctx.drawImage(img, 0, 0, canvas.width, canvas.height);
        resolve(canvas.toDataURL("image/webp", 0.9));
      };
      img.src = raw;
    };
    reader.readAsDataURL(file);
  });
}
