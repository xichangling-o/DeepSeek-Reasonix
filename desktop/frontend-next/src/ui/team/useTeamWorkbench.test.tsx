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

it("starts runs on the selected template and selects what was just saved", async () => {
  const port = new MockPort();
  port.teamTemplates = async () => ({
    templates: [
      { id: "default", roles: [{ id: "review", profile: "review", grant: "read" }] },
      { id: "night-owls", roles: [{ id: "coder", profile: "coder", grant: "write" }] },
    ],
    profiles: [],
  });
  const started: string[] = [];
  port.startTeamRun = async (spec) => { started.push(spec.templateId); };
  port.saveTeamTemplate = async (tmpl) => tmpl;
  const { result } = renderHook(() => useTeamWorkbench(port, "team"));
  await waitFor(() => expect(result.current.catalog).not.toBeNull());

  await result.current.startRun("ship it");
  expect(started).toEqual(["default"]);

  result.current.selectTemplate("night-owls");
  await waitFor(() => expect(result.current.template?.id).toBe("night-owls"));
  const second = await result.current.startRun("ship it again");
  expect(second).toEqual({ ok: true });
  expect(started).toEqual(["default", "night-owls"]);

  await result.current.saveTemplate({ id: "night-owls-v2", roles: [{ id: "review", profile: "review", grant: "read" }] });
  await waitFor(() => expect(result.current.templateId).toBe("night-owls-v2"));
  await result.current.startRun("third");
  expect(started).toEqual(["default", "night-owls", "night-owls-v2"]);
});
