// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import "./testkit";
import { Market } from "./Market";
import { MockPort } from "../port/mock";
import { boot, STORAGE, t } from "../i18n";
import type { AgentPort } from "../port/port";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  localStorage.setItem(STORAGE, "zh");
  boot();
});

const group = (name: string) => within(screen.getByRole("radiogroup", { name: t(name) }));
const radio = (groupName: string, name: string) => group(groupName).getByRole<HTMLButtonElement>("radio", { name: t(name) });

async function draw(lang = "zh") {
  localStorage.setItem(STORAGE, lang);
  boot();
  const port = new MockPort() as unknown as AgentPort;
  const read = vi.spyOn(port, "marketList");
  render(<Market port={port} onInstalled={() => {}} />);
  await waitFor(() => expect(read).toHaveBeenCalledTimes(1));
  return { port, read };
}

it.each(["zh", "en"])("sends the kind selected with the keyboard to the registry (%s)", async (lang) => {
  const { read } = await draw(lang);
  await userEvent.tab();
  await userEvent.tab();
  expect(document.activeElement).toBe(radio("类型", "全部"));
  // The skill and plugin tabs read the marketplace their pickers name, so
  // each kind change names the source it reads and drops the pin filter,
  // which nothing on those markets can honor.
  for (const [key, name, kind, source] of [["ArrowRight", "技能", "skill", "skillhub"], ["ArrowRight", "插件", "plugin", "zcode"]]) {
    await userEvent.keyboard("{" + key + "}");
    expect(document.activeElement).toBe(radio("类型", name));
    expect(radio("类型", name).getAttribute("aria-checked")).toBe("true");
    expect(group("类型").getAllByRole("radio").filter((el) => el.getAttribute("aria-checked") === "true")).toHaveLength(1);
    await waitFor(() => expect(read).toHaveBeenLastCalledWith({ kind, sort: "recommended", q: "", offset: 0, pinned: false, source }));
  }
});

it("switches the skill tab between SkillHub, ClawHub and Trae", async () => {
  const { read } = await draw();
  await userEvent.click(radio("类型", "技能"));
  await waitFor(() => expect(read).toHaveBeenLastCalledWith({ kind: "skill", sort: "recommended", q: "", offset: 0, pinned: false, source: "skillhub" }));
  const picker = () => within(screen.getByRole("radiogroup", { name: t("ext.market_source") }));
  for (const [label, source] of [["ClawHub", "clawhub"], ["Trae", "trae"], ["SkillHub", "skillhub"]]) {
    await userEvent.click(picker().getByRole("radio", { name: label }));
    await waitFor(() => expect(read).toHaveBeenLastCalledWith({ kind: "skill", sort: "recommended", q: "", offset: 0, pinned: false, source }));
  }
});

it.each(["zh", "en"])("sends the sort selected with the keyboard to the registry (%s)", async (lang) => {
  const { read } = await draw(lang);
  radio("排序", "推荐").focus();
  for (const [key, name, sort] of [["ArrowRight", "近期热门", "trending"], ["ArrowRight", "安装最多", "installs"]]) {
    await userEvent.keyboard("{" + key + "}");
    expect(document.activeElement).toBe(radio("排序", name));
    expect(radio("排序", name).getAttribute("aria-checked")).toBe("true");
    await waitFor(() => expect(read).toHaveBeenLastCalledWith({ kind: "", sort, q: "", offset: 0, pinned: true }));
  }
});

it.each(["zh", "en"])("gives each filter group one Tab stop after pointer selection (%s)", async (lang) => {
  await draw(lang);
  await userEvent.click(radio("类型", "插件"));
  // The plugin tab adds the marketplace picker between the kind and the sort.
  await userEvent.tab();
  expect(document.activeElement).toBe(within(screen.getByRole("radiogroup", { name: t("ext.market_source") })).getByRole("radio", { name: "ZCode" }));
  await userEvent.tab();
  expect(document.activeElement).toBe(radio("排序", "推荐"));
  await userEvent.tab({ shift: true });
  expect(document.activeElement).toBe(within(screen.getByRole("radiogroup", { name: t("ext.market_source") })).getByRole("radio", { name: "ZCode" }));
  await userEvent.tab({ shift: true });
  expect(document.activeElement).toBe(radio("类型", "插件"));
  await userEvent.click(radio("排序", "最新"));
  // The pin filter is disabled on a third-party market: nothing there is pinned.
  expect(screen.getByRole<HTMLInputElement>("checkbox", { name: t("ext.pinned_only") }).disabled).toBe(true);
});

it("filters and opens a package using only the keyboard without installing it", async () => {
  const { port, read } = await draw();
  const detail = vi.spyOn(port, "marketDetail");
  const install = vi.spyOn(port, "installMarket");
  await userEvent.tab();
  await userEvent.keyboard("review");
  await waitFor(() => expect(read).toHaveBeenLastCalledWith(expect.objectContaining({ q: "review" })));
  await userEvent.tab();
  await userEvent.keyboard("{ArrowRight}{ArrowRight}");
  await userEvent.tab();
  expect(document.activeElement).toBe(within(screen.getByRole("radiogroup", { name: t("ext.market_source") })).getByRole("radio", { name: "ZCode" }));
  await userEvent.tab();
  expect(document.activeElement).toBe(radio("排序", "推荐"));
  await userEvent.keyboard("{ArrowRight}{ArrowRight}{ArrowRight}");
  // The pin filter stays disabled on a third-party market, so one more tab
  // skips it and lands on the first card of the answer that just arrived.
  await waitFor(() => expect(read).toHaveBeenLastCalledWith({ kind: "plugin", sort: "new", q: "review", offset: 0, pinned: false, source: "zcode" }));
  await screen.findByRole("button", { name: /review-kit/ });
  await userEvent.tab();
  expect(document.activeElement).toBe(screen.getByRole("button", { name: /review-kit/ }));
  await userEvent.keyboard("{Enter}");
  await waitFor(() => expect(detail).toHaveBeenCalledExactlyOnceWith("acme/review-kit", { refresh: false, source: "zcode" }));
  await screen.findByRole("button", { name: t("ext.see_what_it_installs") });
  expect(install).not.toHaveBeenCalled();
});

it("preserves pointer and Space selection", async () => {
  const { read } = await draw();
  await userEvent.click(radio("类型", "主题"));
  radio("排序", "最新").focus();
  await userEvent.keyboard(" ");
  await waitFor(() => expect(read).toHaveBeenLastCalledWith({ kind: "theme", sort: "new", q: "", offset: 0, pinned: true }));
});
