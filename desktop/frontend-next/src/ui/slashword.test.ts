import { describe, expect, it } from "vitest";
import { atWord, hashWord, inSlashWord, mightComplete, slashWord } from "./slashword";

describe("slash words in the composer", () => {
  it("opens a skill word directly after prose as well as after a space", () => {
    expect(slashWord("你才测/", 4)).toEqual({ from: 3, to: 4, token: "/" });
    expect(slashWord("你才测/use", 7)).toEqual({ from: 3, to: 7, token: "/use" });
    expect(slashWord("你才测 /", 5)).toEqual({ from: 4, to: 5, token: "/" });
    expect(slashWord("先看一下 /in", 8)).toEqual({ from: 5, to: 8, token: "/in" });
  });

  it("leaves the line-start slash to the leading-slash branch", () => {
    expect(slashWord("/use", 4)).toBeNull();
    expect(slashWord("", 0)).toBeNull();
  });

  it("does not treat URLs, paths, numbers or double slashes as skill words", () => {
    expect(slashWord("https://example.com", 20)).toBeNull();
    expect(slashWord("src/main.ts", 11)).toBeNull();
    expect(slashWord("12/30", 5)).toBeNull();
    expect(slashWord("foo //bar", 9)).toBeNull();
    expect(slashWord("a/b", 3)).toBeNull();
  });

  it("announces waiting only inside a slash word", () => {
    expect(inSlashWord("你才测/", 4)).toBe(true);
    expect(inSlashWord("你才测 /us", 7)).toBe(true);
    expect(inSlashWord("/", 1)).toBe(true);
    expect(inSlashWord("/review 审查一下", 11)).toBe(false);
    expect(inSlashWord("src/main", 8)).toBe(false);
    expect(inSlashWord("https://x", 9)).toBe(false);
  });

  it("asks for completion only on the token under the caret", () => {
    expect(mightComplete("/", 1)).toBe(true);
    expect(mightComplete("看一下 @no", 8)).toBe(true);
    expect(mightComplete("看看 #旧", 6)).toBe(true);
    expect(mightComplete("联系 me@example.com", 18)).toBe(false);
    expect(mightComplete("一句普通的话", 6)).toBe(false);
    expect(mightComplete("# 标题\n正文", 8)).toBe(false);
    expect(atWord("@my\\ dir/", 9)).toBe(true);
    expect(hashWord("hello #", 7)).toBe(true);
    expect(atWord("mail a@b", 9)).toBe(false);
  });
});
