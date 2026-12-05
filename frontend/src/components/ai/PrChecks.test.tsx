// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { analyzePrCiFailure, listPrChecks } from "../../lib/ipc/commands";
import type * as commands from "../../lib/ipc/commands";
import { translate } from "../../state/languageStore";
import type { PrCheck } from "../../types/domain";
import { PrChecks } from "./PrChecks";

// The block reaches Go through this module; its two calls are stubs.
vi.mock("../../lib/ipc/commands", async (original) => ({
  ...(await original<typeof commands>()),
  listPrChecks: vi.fn(),
  analyzePrCiFailure: vi.fn(),
}));

const list = vi.mocked(listPrChecks);
const analyze = vi.mocked(analyzePrCiFailure);

const check = (name: string, state: PrCheck["state"], detail = ""): PrCheck => ({ name, state, url: "", detail });

beforeEach(() => {
  list.mockReset();
  analyze.mockReset();
});
afterEach(cleanup);

describe("PrChecks", () => {
  it("renders nothing for a pull request with no checks, or whose checks cannot be read", async () => {
    list.mockResolvedValueOnce([]);
    const empty = render(<PrChecks projectId="p1" prId={7} />);
    await waitFor(() => expect(list).toHaveBeenCalledTimes(1));
    expect(empty.container.textContent).toBe("");
    cleanup();

    list.mockRejectedValueOnce(new Error("403"));
    const refused = render(<PrChecks projectId="p1" prId={7} />);
    await waitFor(() => expect(list).toHaveBeenCalledTimes(2));
    expect(refused.container.textContent).toBe("");
  });

  it("sums the checks up and offers no diagnosis when none failed", async () => {
    list.mockResolvedValue([check("Backend", "passed"), check("Deploy", "running")]);
    render(<PrChecks projectId="p1" prId={7} />);

    await screen.findByText(`${translate("pr.checks.running", { n: 1 })} · ${translate("pr.checks.passed", { n: 1 })}`);
    expect(screen.queryByText(translate("pr.checks.analyze"))).toBeNull();
  });

  it("diagnoses a failure in its three parts", async () => {
    list.mockResolvedValue([check("Renderer", "passed"), check("Backend", "failed", "1 test failed")]);
    analyze.mockResolvedValue({ failed: "TestGreet", cause: "app.go:4", fix: "Restore it", raw: "…" });
    render(<PrChecks projectId="p1" prId={7} />);

    fireEvent.click(await screen.findByText(translate("pr.checks.analyze")));

    await screen.findByText("TestGreet");
    expect(analyze).toHaveBeenCalledWith("p1", 7, expect.stringMatching(/^ci-/));
    expect(screen.getByText(translate("pr.checks.whatFailed"))).toBeTruthy();
    expect(screen.getByText("app.go:4")).toBeTruthy();
    expect(screen.getByText("Restore it")).toBeTruthy();
    // The list opened with it, failed first, with what the host said.
    expect(screen.getByText("1 test failed")).toBeTruthy();
    expect(screen.getByText(translate("pr.checks.analyzeAgain"))).toBeTruthy();
  });

  it("shows the answer whole when the model did not keep to the three parts", async () => {
    list.mockResolvedValue([check("Backend", "failed")]);
    analyze.mockResolvedValue({ failed: "", cause: "", fix: "", raw: "The log was cut before the error." });
    render(<PrChecks projectId="p1" prId={7} />);

    fireEvent.click(await screen.findByText(translate("pr.checks.analyze")));

    await screen.findByText("The log was cut before the error.");
    expect(screen.getByText(translate("pr.checks.analysis"))).toBeTruthy();
    expect(screen.queryByText(translate("pr.checks.whatFailed"))).toBeNull();
  });

  it("says why a diagnosis failed, and says nothing when it was stopped", async () => {
    list.mockResolvedValue([check("Backend", "failed")]);
    analyze.mockRejectedValueOnce(new Error("engine not found"));
    render(<PrChecks projectId="p1" prId={7} />);

    fireEvent.click(await screen.findByText(translate("pr.checks.analyze")));
    expect((await screen.findByRole("alert")).textContent).toContain("engine not found");

    analyze.mockRejectedValueOnce(new Error("RUN_CANCELLED::stopped"));
    fireEvent.click(screen.getByText(translate("pr.checks.analyze")));
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  });
});
