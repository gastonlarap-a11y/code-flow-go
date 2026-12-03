import { usePlatform } from "../../lib/platform";
import { CommandBar } from "../common/CommandBar";
import { MacControlsSpacer, WindowsControls } from "./WindowControls";

/**
 * The strip across the top of the window: search, and the window's own controls.
 *
 * It used to be the whole of the app's chrome — context, back/forward, search, git actions, the AI
 * menu and the panel toggles in one 48px band. All of that except search moved to the status bar at
 * the bottom (`StatusBar.tsx`, UX-REDESIGN IV.7), so the one control you type into is centred and
 * alone, and the empty space on either side of it is what you drag the window by.
 *
 * Window controls stay at the edges the OS puts them: a spacer on the left under macOS's traffic
 * lights, real caption buttons on the far right under Windows. The spacers on both sides are equal,
 * so the search box sits in the true centre of the window rather than of what is left of it.
 *
 * The height is the traffic lights' to choose, not ours. `MacTitleBarHiddenInset` puts them in a
 * toolbar-height band, centred about 25pt from the top on macOS 26, and Wails has no option to move
 * them — so on macOS the strip is 48px, which puts the search box within a point or two of them. At
 * 40px they sat five points low, next to the bottom edge (measured on a Retina screenshot). Windows
 * draws its own caption buttons in the strip, so there it can be the thinner 40px.
 */
export function CommandHeader() {
  const isMac = usePlatform() === "macos";

  return (
    <header
      data-drag-region
      className={`relative flex ${isMac ? "h-12" : "h-10"} shrink-0 items-center gap-2 px-2`}
      style={{ background: "var(--cf-chrome-bg)" }}
    >
      {isMac ? <MacControlsSpacer /> : <div className="w-1" />}
      <CommandBar />
      {isMac ? <MacControlsSpacer /> : <WindowsControls />}
    </header>
  );
}
