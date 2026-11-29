/** 学习页的页头。现在只是共享模块外壳的薄封装：标题、返回、主操作、标签与分段都来自 shell/module-chrome，学习页不再自带一套字号和标签样式。 */

import type { ReactNode } from "react";
import { cn } from "../../lib/utils";
import { ModuleHeader, ModuleSegment, ModuleTabs } from "../shell/module-chrome";

/** LearnShell 画出返回、标题、一句说明和可选的一个动作。scroll 为假时内容区自己撑满高度。 */
export function LearnShell(props: {
  title: string;
  subtitle?: string;
  action?: ReactNode;
  back?: { label: string; onClick: () => void };
  tabs?: ReactNode;
  children: ReactNode;
  scroll?: boolean;
}) {
  return (
    <div className="flex h-full min-h-0 flex-col">
      <ModuleHeader
        title={props.title}
        subtitle={props.subtitle}
        action={props.action}
        back={props.back}
        tabs={props.tabs}
        width="full"
        className="[&>div]:px-8"
      />
      <div className={cn("min-h-0 flex-1", props.scroll === false ? "flex flex-col" : "overflow-auto")}>{props.children}</div>
    </div>
  );
}

/** LearnTabs 用下划线切换同一页里的几块。选项不换行，窄时横向滚动。 */
export function LearnTabs(props: {
  label: string;
  items: { id: string; label: string }[];
  value: string;
  onChange: (id: string) => void;
}) {
  return <ModuleTabs label={props.label} items={props.items} value={props.value} onChange={props.onChange} />;
}

/** LearnSegment 是一组互斥的短标签。每个标签保持一行。 */
export function LearnSegment(props: {
  label: string;
  value: string;
  options: { id: string; label: string }[];
  onChange: (id: string) => void;
}) {
  return <ModuleSegment label={props.label} value={props.value} options={props.options} onChange={props.onChange} />;
}
