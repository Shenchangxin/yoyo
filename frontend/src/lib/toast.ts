/**
 * 拥有：应用内操作反馈的统一入口。
 * 不再弹右下角的提示条：成功、普通提示和加载中都不出声，界面自己的变化就是反馈。
 * 错误不吞掉：转给订阅者，由主窗口写进界面里已有的错误横幅（ws.err）。
 * 不拥有：横幅怎么画，那是 App.tsx 的事。
 */

/** ToastOpts 沿用旧调用的写法，只认 id；action、description 等字段不再有去处，直接忽略。 */
type ToastOpts = { id?: string | number; [key: string]: unknown };

type ErrorSink = (message: string) => void;

const sinks = new Set<ErrorSink>();
let seq = 0;

/** onToastError 订阅错误。返回取消订阅的函数。没有订阅者时错误会丢掉，所以主窗口要在挂上时订阅。fn 在每条非空错误到达时被调用。 */
export function onToastError(fn: ErrorSink): () => void {
  sinks.add(fn);
  return () => {
    sinks.delete(fn);
  };
}

/** quiet 什么都不显示。返回传入的 id，没有就给一个递增编号，让「加载中再换成结果」的旧写法照常拿到 id。 */
function quiet(_message?: unknown, opts?: ToastOpts): string | number {
  return opts?.id ?? ++seq;
}

/** fail 把错误交给订阅者。Error 取 message，其它转成字符串，空白的不转发。 */
function fail(message: unknown, opts?: ToastOpts): string | number {
  const text = typeof message === "string" ? message : message instanceof Error ? message.message : String(message ?? "");
  if (text.trim()) sinks.forEach((fn) => fn(text));
  return opts?.id ?? ++seq;
}

/** toast 既能像 sonner 那样直接调用 toast("...")，也带 success、error 等方法。直接调用等同 quiet。 */
export const toast = Object.assign((message?: unknown, opts?: ToastOpts): string | number => quiet(message, opts), {
  success: quiet,
  message: quiet,
  info: quiet,
  warning: quiet,
  loading: quiet,
  dismiss: (_id?: string | number): void => {},
  error: fail,
});
