import assert from "node:assert/strict";
import { describe, it } from "node:test";
import { expandLiveItems, liveQuietFor } from "./stream-fold.ts";

/**
 * 拥有：一帧合并的 yoyo:item 要拆回单条，并且记下事件还在流动。
 * 不拥有：转录怎么折这些条目。
 */

describe("expandLiveItems", () => {
  /** 单条信封原样交回去。 */
  it("passes a single envelope through", () => {
    const raw = { name: "yoyo:item", data: { seq: 1, type: "assistant", event: { type: "assistant" } } };
    const got: unknown[] = [];
    expandLiveItems(raw, (one) => got.push(one));
    assert.deepEqual(got, [raw]);
    assert.equal(liveQuietFor(60_000), false);
  });

  /** 同一帧里的多条按顺序拆开。 */
  it("fans a frame of items out in order", () => {
    const raw = { name: "yoyo:item", data: { items: [{ seq: 1 }, { seq: 2 }] } };
    const got: unknown[] = [];
    expandLiveItems(raw, (one) => got.push(one));
    assert.deepEqual(got, [{ seq: 1 }, { seq: 2 }]);
  });
});
