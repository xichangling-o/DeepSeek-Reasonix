// @vitest-environment jsdom
import { cleanup, renderHook, waitFor } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { MockPort } from "../../port/mock";
import type { TeamBoard } from "../../port/team";
import { useTeamWorkbench } from "./useTeamWorkbench";

afterEach(cleanup);

it("treats a board whose tasks field arrived as null as empty instead of throwing", async () => {
  const port = new MockPort();
  port.teamBoard = async () => ({
    schema: 1, sessionId: "s", templateId: "", goal: "", tasks: null as unknown as TeamBoard["tasks"],
  });
  const { result } = renderHook(() => useTeamWorkbench(port, "team"));
  await waitFor(() => expect(result.current.board).not.toBeNull());
  expect(result.current.active).toBe(false);
});
