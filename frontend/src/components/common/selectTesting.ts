import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

/**
 * Driving `Select` from a component test. Test-only; nothing in the app imports it.
 *
 * Opened from the keyboard, as a keyboard user opens it: Base UI opens the list on `mousedown`, and
 * under jsdom a simulated click alternates between opening it and leaving it shut, while ArrowDown
 * on the focused trigger opens it every time. In a real browser a click opens it too (the kit's own
 * stories click). The key goes to the trigger itself rather than to whatever holds focus, because a
 * dialog closing just before hands focus back to its opener a moment later.
 */
export async function openSelect(trigger: HTMLElement): Promise<void> {
  act(() => trigger.focus());
  fireEvent.keyDown(trigger, { key: "ArrowDown" });
  await screen.findByRole("listbox");
}

/** Opens the select and clicks the option, then waits for the list to be gone. */
export async function chooseOption(trigger: HTMLElement, option: string): Promise<void> {
  await openSelect(trigger);
  await userEvent.click(screen.getByRole("option", { name: option }));
  await waitFor(() => {
    if (screen.queryByRole("listbox")) throw new Error("the list is still open");
  });
}
