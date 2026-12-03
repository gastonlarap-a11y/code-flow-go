import {
  Blocks,
  Bot,
  FolderGit2,
  GitBranch,
  Globe,
  Keyboard,
  PackageCheck,
  PackagePlus,
  Palette,
  Plug,
  RefreshCw,
  ShieldCheck,
  Workflow,
  Zap,
  type LucideIcon,
} from "lucide-react";
import type { TranslationKey } from "./i18n/translations";

/**
 * Every section of Settings, declared once — the same move `lib/modules.ts` made for the views.
 *
 * The settings nav and the command bar each kept a hand-written list, and they had drifted: the
 * command bar's was in a different order and had no Requirements, so "requirements" typed into it
 * found nothing while every "install it" notice in the app sent people there. Both now read this
 * array, and `SettingsSectionId` is derived from it, so a section added here is a section both offer.
 *
 * Here rather than in `SettingsView` because that view is lazy — twelve panels behind one import —
 * and the command bar is on the first paint. Metadata only, no React, for the same reason as the
 * module registry.
 */
export interface SettingsSection {
  id: string;
  labelKey: TranslationKey;
  icon: LucideIcon;
  /**
   * `global` applies across every workspace. `workspace` is what applies to the *active* one only —
   * everything Claude reads when it reviews a pull request (context, instructions, skills, MCP
   * servers). A section listing one row per workspace, like the git identities, is global: it is an
   * overview of all of them, not a setting of the active one.
   */
  group: "global" | "workspace";
}

export const SETTINGS_SECTIONS = [
  { id: "general", labelKey: "settings.general", icon: Globe, group: "global" },
  { id: "appearance", labelKey: "settings.appearance", icon: Palette, group: "global" },
  { id: "keybindings", labelKey: "shortcuts.title", icon: Keyboard, group: "global" },
  { id: "projects", labelKey: "settings.projects", icon: FolderGit2, group: "global" },
  { id: "git", labelKey: "settings.git", icon: GitBranch, group: "global" },
  // Not `Plug` — that one is MCPs, and two plugs in one nav list name nothing.
  // Was `azure`, which stopped being true when GitHub joined it, so the id says what it is now.
  { id: "integrations", labelKey: "settings.integrationsSection", icon: Blocks, group: "global" },
  { id: "claude", labelKey: "settings.aiSection", icon: Bot, group: "global" },
  { id: "api", labelKey: "api.settings.title", icon: Zap, group: "global" },
  // What the features need installed, and how to get it (REQ-003). Read once on a new machine, then
  // rarely — but always there to send a person to from a feature that needs something installed.
  { id: "requirements", labelKey: "requirements.section", icon: PackageCheck, group: "global" },
  // Its own section rather than the middle of General, between the language and quitting the app:
  // "is there a new version" is a question with its own answer, and the place to look for it should
  // be the one with its name.
  { id: "updates", labelKey: "settings.updatesTitle", icon: RefreshCw, group: "global" },
  { id: "review", labelKey: "settings.review", icon: ShieldCheck, group: "workspace" },
  { id: "sdd", labelKey: "settings.sdd", icon: Workflow, group: "workspace" },
  { id: "skills", labelKey: "settings.skills", icon: PackagePlus, group: "workspace" },
  { id: "mcps", labelKey: "settings.mcps", icon: Plug, group: "workspace" },
] as const satisfies readonly SettingsSection[];

/** The id of any settings section. Derived, so it cannot drift from the array above. */
export type SettingsSectionId = (typeof SETTINGS_SECTIONS)[number]["id"];

export function sectionsInGroup(group: SettingsSection["group"]): readonly (typeof SETTINGS_SECTIONS)[number][] {
  return SETTINGS_SECTIONS.filter((section) => section.group === group);
}
