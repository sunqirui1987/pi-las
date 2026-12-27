/** 浏览器验证真实 MP4 解码，索引和存储响应由用例明确提供。 */
import { expect, test } from "@playwright/test";
import { resolve } from "node:path";
import type { PreviewSample } from "../src/adapters/datasets/datasets";
import { loginAsMember } from "./login";

const datasetId = "ds-video-browser";
const path = "**/internal/datasets/" + datasetId;
const clip = resolve(
  __dirname,
  "../../data/input/embodied-caption-demo/videos/observation.images.front/chunk-000/file-000.mp4",
);
const front = "observation.images.front";
const wrist = "observation.images.wrist";

/** 让目标片段和其对应的机位、任务、时间范围可独立断言。 */
function sample(index: number, revision = "initial"): PreviewSample {
  return {
    sample_id: "sample-" + index,
    input_revision: revision,
    episode: {
      episode_index: index,
      length: 8,
      fps: 10,
      tasks: ["把积木放入托盘"],
      cameras: [
        { camera_key: front, from_seconds: 0, to_seconds: 0.8 },
        { camera_key: wrist, from_seconds: 2, to_seconds: 2.8 },
      ],
    },
  };
}

/** 逐页访问录制，重新读取片段后恢复播放，切换时更新信息。 */
test("浏览 Episode、播放不同机位并处理失效与暂时故障", async ({ page }) => {
  await loginAsMember(page);
  let revision = "initial";
  let wristUnavailable = true;
  const requests: string[] = [];
  await page.route(path, (route) =>
    route.fulfill({
      json: {
        dataset_id: datasetId,
        name: "录制检查",
        format: "LEROBOT_V3",
        source: "KODO",
        episodes: 21,
      },
    }),
  );
  await page.route(path + "/preview?**", (route) => {
    const page = Number(
      new URL(route.request().url()).searchParams.get("page"),
    );
    const samples =
      page === 1
        ? Array.from({ length: 20 }, (_, index) => sample(index, revision))
        : [sample(20, revision)];
    return route.fulfill({
      json: {
        samples,
        page,
        page_size: 20,
        total: 21,
        issues: [],
        empty: false,
      },
    });
  });
  await page.route(path + "/preview/video?**", (route) => {
    const query = new URL(route.request().url()).searchParams;
    const camera = query.get("camera_key");
    requests.push(
      [query.get("episode"), camera, query.get("input_revision")].join("/"),
    );
    if (camera === wrist && wristUnavailable) {
      return route.fulfill({
        status: 502,
        json: { message: "存储暂时不可读" },
      });
    }
    if (
      query.get("episode") === "20" &&
      query.get("input_revision") === "initial"
    ) {
      revision = "updated";
      return route.fulfill({
        status: 409,
        json: { message: "录制索引已变化" },
      });
    }
    return route.fulfill({ path: clip, contentType: "video/mp4" });
  });

  await page.goto("/datasets/" + datasetId);
  const browser = page.getByRole("region", { name: "样本预览结果" });
  await expect(
    browser.getByText("21 条 Episode", { exact: true }),
  ).toBeVisible();
  await expect(browser.getByText("把积木放入托盘")).toBeVisible();
  await expect(browser.getByText("10 FPS")).toBeVisible();
  const frontVideo = browser.getByLabel("前置相机视频");
  await expect(frontVideo).toBeVisible();
  await expect
    .poll(() =>
      frontVideo.evaluate((video: HTMLVideoElement) => video.videoWidth),
    )
    .toBeGreaterThan(0);
  await frontVideo.evaluate((video: HTMLVideoElement) => video.play());
  await expect
    .poll(() =>
      frontVideo.evaluate((video: HTMLVideoElement) => video.currentTime),
    )
    .toBeGreaterThan(0);
  expect([...new Set(requests)]).toEqual(["0/" + front + "/initial"]);

  await browser.getByRole("button", { name: "腕部相机" }).click();
  await expect(frontVideo).toHaveCount(0);
  await expect(browser.getByRole("alert")).toContainText("存储暂时不可读");
  await expect(browser.getByText("2 秒 – 2.8 秒")).toBeVisible();
  wristUnavailable = false;
  await browser.getByRole("button", { name: "重新加载视频" }).click();
  await expect(browser.getByLabel("腕部相机视频")).toBeVisible();

  await browser.getByRole("button", { name: "下一页" }).click();
  await expect(
    browser.getByRole("heading", { name: "Episode 20" }),
  ).toBeVisible();
  await expect(browser.getByRole("alert")).toContainText("录制索引已变化");
  await browser.getByRole("button", { name: "刷新录制列表" }).click();
  await expect(browser.getByLabel("腕部相机视频")).toBeVisible();
  expect(requests.at(-1)).toBe("20/" + wrist + "/updated");

  await page.setViewportSize({ width: 390, height: 720 });
  await expect(browser.getByText(wrist, { exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    390,
  );
  await browser.getByRole("button", { name: "上一页" }).click();
  await browser.getByRole("button", { name: /^Episode 1 / }).click();
  await expect(
    browser.getByRole("heading", { name: "Episode 1", exact: true }),
  ).toBeVisible();
});
