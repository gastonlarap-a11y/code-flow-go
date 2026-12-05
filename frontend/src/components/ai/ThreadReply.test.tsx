// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { draftPrThreadReply, replyPrThread } from "../../lib/ipc/commands";
import type * as commands from "../../lib/ipc/commands";
import { confirmAction } from "../../state/confirmStore";
import type * as confirmStore from "../../state/confirmStore";
import { translate } from "../../state/languageStore";
import { ThreadReply } from "./ThreadReply";

// The reply reaches Go through this module; its two calls are stubs.
vi.mock("../../lib/ipc/commands", async (original) => ({
  ...(await original<typeof commands>()),
  draftPrThreadReply: vi.fn(),
  replyPrThread: vi.fn(),
}));
// The confirmation is a dialog mounted at the app's root; here it is the answer alone.
vi.mock("../../state/confirmStore", async (original) => ({
  ...(await original<typeof confirmStore>()),
  confirmAction: vi.fn(),
}));

const draft = vi.mocked(draftPrThreadReply);
const post = vi.mocked(replyPrThread);
const confirm = vi.mocked(confirmAction);

const box = () => screen.getByLabelText<HTMLTextAreaElement>(translate("pr.reply.label"));
const postButton = () => screen.getByText(translate("pr.reply.post")).closest("button");

beforeEach(() => {
  draft.mockReset();
  post.mockReset();
  confirm.mockReset();
  confirm.mockResolvedValue(true);
});
afterEach(cleanup);

function open(onReplied = vi.fn()) {
  render(<ThreadReply projectId="p1" prId={7} threadId={42} onReplied={onReplied} />);
  fireEvent.click(screen.getByText(translate("pr.reply.open")));
  return onReplied;
}

describe("ThreadReply", () => {
  it("posts nothing while the box is empty", () => {
    open();

    expect(postButton()?.disabled).toBe(true);
  });

  it("puts the model's draft in the box for the user to edit, and posts nothing by itself", async () => {
    draft.mockResolvedValue("Lo pide el ticket.");
    open();

    fireEvent.click(screen.getByText(translate("pr.reply.draft")));

    await waitFor(() => expect(box().value).toBe("Lo pide el ticket."));
    expect(draft).toHaveBeenCalledWith("p1", 7, 42, expect.stringMatching(/^reply-/));
    expect(confirm).not.toHaveBeenCalled();
    expect(post).not.toHaveBeenCalled();
  });

  it("asks before a draft replaces what the user wrote", async () => {
    confirm.mockResolvedValue(false);
    open();
    fireEvent.change(box(), { target: { value: "Mis palabras" } });

    fireEvent.click(screen.getByText(translate("pr.reply.draft")));

    await waitFor(() => expect(confirm).toHaveBeenCalledTimes(1));
    expect(draft).not.toHaveBeenCalled();
    expect(box().value).toBe("Mis palabras");
  });

  it("posts what is in the box once the user confirms, then tells the caller", async () => {
    post.mockResolvedValue(null);
    const onReplied = open();
    fireEvent.change(box(), { target: { value: "Gracias, lo cambio." } });

    fireEvent.click(screen.getByText(translate("pr.reply.post")));

    await waitFor(() => expect(onReplied).toHaveBeenCalledTimes(1));
    expect(post).toHaveBeenCalledWith("p1", 7, 42, "Gracias, lo cambio.");
    // Back to the closed state: the reply is on the host now, not in a box.
    expect(screen.getByText(translate("pr.reply.open"))).toBeTruthy();
  });

  it("posts nothing when the user does not confirm", async () => {
    confirm.mockResolvedValue(false);
    const onReplied = open();
    fireEvent.change(box(), { target: { value: "Gracias." } });

    fireEvent.click(screen.getByText(translate("pr.reply.post")));

    await waitFor(() => expect(confirm).toHaveBeenCalledTimes(1));
    expect(post).not.toHaveBeenCalled();
    expect(onReplied).not.toHaveBeenCalled();
    expect(box().value).toBe("Gracias.");
  });

  it("keeps the text when the host refuses it", async () => {
    post.mockRejectedValue(new Error("403"));
    const onReplied = open();
    fireEvent.change(box(), { target: { value: "Gracias." } });

    fireEvent.click(screen.getByText(translate("pr.reply.post")));

    await waitFor(() => expect(post).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(postButton()?.disabled).toBe(false));
    expect(box().value).toBe("Gracias.");
    expect(onReplied).not.toHaveBeenCalled();
  });
});
