import { test } from "node:test";
import assert from "node:assert/strict";
import { videoStageOf } from "./video-stage.ts";

test("short-film studio and task history each get their own stage", () => {
  assert.equal(videoStageOf("studio", false), "studio");
  assert.equal(videoStageOf("tasks", false), "tasks");
});

test("canvas-world panes share the canvas stage", () => {
  assert.equal(videoStageOf("canvas", false), "canvas");
  assert.equal(videoStageOf("drama", false), "canvas");
});

test("an open drama board wins over canvas and task panes", () => {
  assert.equal(videoStageOf("drama", true), "drama-board");
  assert.equal(videoStageOf("tasks", true), "drama-board");
  assert.equal(videoStageOf("create", true), "drama-board");
});

test("the studio pane keeps its stage even when the board flag is left on", () => {
  assert.equal(videoStageOf("studio", true), "studio");
});

test("panes with no stage fall through to none", () => {
  assert.equal(videoStageOf("create", false), "none");
  assert.equal(videoStageOf("chat", false), "none");
});
