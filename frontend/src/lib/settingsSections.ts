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
  SquareTerminal,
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
  /**
   * The labels of the settings the section holds, as the search in Settings finds them (`lib/
   * settingsSearch.ts`). Labels only — a hint or a confirmation would match words nobody looks a
   * setting up by — and never a key with `{placeholders}`, which would be searched unfilled. A
   * control added to a panel adds its label here, or the search cannot find it.
   */
  keywords: readonly TranslationKey[];
}

export const SETTINGS_SECTIONS = [
  {
    id: "general",
    labelKey: "settings.general",
    icon: Globe,
    group: "global",
    keywords: ["settings.language", "settings.appLifecycle", "settings.quitApp", "settings.resetData"],
  },
  {
    id: "appearance",
    labelKey: "settings.appearance",
    icon: Palette,
    group: "global",
    keywords: [
      "settings.themeLight",
      "settings.themeDark",
      "settings.themeSystem",
      "settings.accentColor",
      "settings.codeTheme",
      "settings.editorThemes",
      "settings.treeDensity",
      "settings.ambientBg",
    ],
  },
  {
    id: "keybindings",
    labelKey: "shortcuts.title",
    icon: Keyboard,
    group: "global",
    keywords: ["shortcuts.resetAll"],
  },
  {
    id: "projects",
    labelKey: "settings.projects",
    icon: FolderGit2,
    group: "global",
    keywords: [
      "settings.projectsTitle",
      "settings.addWorkspace",
      "settings.renameWorkspace",
      "settings.projectFetchOnOpen",
      "settings.workspaceFetchOnOpen",
    ],
  },
  {
    id: "git",
    labelKey: "settings.git",
    icon: GitBranch,
    group: "global",
    keywords: [
      "settings.gitTitle",
      "settings.autoFetchLabel",
      "settings.fetchOnOpenLabel",
      "settings.secretScanLabel",
      "settings.gitWorkspaceIdentitiesTitle",
      "settings.name",
      "settings.email",
    ],
  },
  // Not `Plug` — that one is MCPs, and two plugs in one nav list name nothing.
  // Was `azure`, which stopped being true when GitHub joined it, so the id says what it is now.
  {
    id: "integrations",
    labelKey: "settings.integrationsSection",
    icon: Blocks,
    group: "global",
    keywords: [
      "settings.integrationsTitle",
      "settings.personalAccessToken",
      "settings.organization",
      "settings.editConnection",
      "settings.githubHostLabel",
    ],
  },
  {
    id: "claude",
    labelKey: "settings.aiSection",
    icon: Bot,
    group: "global",
    keywords: [
      "settings.aiSectionTitle",
      "settings.providersTitle",
      "settings.apiKeyLabel",
      "settings.endpointLabel",
      "settings.binaryLabel",
      "settings.baseModel",
      "settings.allowedTools",
      "settings.taskRoutingTitle",
      "task.reviewVerify",
      "settings.templatesTitle",
    ],
  },
  {
    id: "api",
    labelKey: "api.settings.title",
    icon: Zap,
    group: "global",
    keywords: [
      "api.settings.network",
      "api.settings.timeout",
      "api.settings.followRedirects",
      "api.settings.verifySsl",
      "api.settings.sendCookies",
      "api.settings.proxy",
      "api.settings.certificates",
      "api.settings.clientCerts",
      "api.settings.caCert",
      "api.settings.maxResponse",
      "api.settings.saveHistory",
      "api.settings.historyLimit",
    ],
  },
  // What the features need installed, and how to get it (REQ-003). Read once on a new machine, then
  // rarely — but always there to send a person to from a feature that needs something installed.
  {
    id: "requirements",
    labelKey: "requirements.section",
    icon: PackageCheck,
    group: "global",
    keywords: [
      "requirements.title",
      "requirements.toolsTitle",
      "requirements.enginesTitle",
      "agentCli.title",
      "agentCli.mode",
      "agentCli.updateAll",
    ],
  },
  // Its own section rather than the middle of General, between the language and quitting the app:
  // "is there a new version" is a question with its own answer, and the place to look for it should
  // be the one with its name.
  {
    id: "updates",
    labelKey: "settings.updatesTitle",
    icon: RefreshCw,
    group: "global",
    keywords: ["settings.currentVersion", "settings.checkForUpdates"],
  },
  {
    id: "review",
    labelKey: "settings.review",
    icon: ShieldCheck,
    group: "workspace",
    keywords: [
      "settings.reviewTabStandard",
      "settings.reviewTabContext",
      "settings.contextSource",
      "settings.contextScope",
      "settings.contextPatterns",
      "settings.reviewTabMemories",
      "settings.reviewOutputMode",
      "settings.reviewLanguage",
      "settings.reviewVerification",
      "settings.fixVerifyCommand",
    ],
  },
  {
    id: "sdd",
    labelKey: "settings.sdd",
    icon: Workflow,
    group: "workspace",
    keywords: ["settings.sddTabGuide", "settings.sddTabAgents", "settings.sddTabStages", "settings.sddNewAgent", "settings.sddAgentRole", "settings.sddAgentEffort", "settings.sddSeed"],
  },
  {
    id: "skills",
    labelKey: "settings.skills",
    icon: PackagePlus,
    group: "workspace",
    keywords: ["settings.skillsTitle", "settings.installSkill", "settings.skillCreateCustom"],
  },
  {
    id: "mcps",
    labelKey: "settings.mcps",
    icon: Plug,
    group: "workspace",
    keywords: [
      "settings.mcpsTitle",
      "settings.addMcp",
      "settings.mcpCommand",
      "settings.mcpArgs",
      "settings.mcpEnv",
      "settings.mcpsUnattended",
    ],
  },
  {
    id: "agentConsoles",
    labelKey: "settings.agentConsoles",
    icon: SquareTerminal,
    group: "workspace",
    keywords: ["settings.agentInstructions", "settings.agentInstructionsHint", "settings.protectedCommands", "settings.agentAllowed", "settings.agentAllowedHint", "settings.agentPermissionsHeading", "settings.agentPermissions", "settings.agentPermissionsAutoHint", "settings.agentPermissionsAuto", "settings.agentPermissionsRules", "agents.notifySetting", "settings.agentTransport", "settings.agentTransportHint", "settings.pipelineAutoResume", "settings.pipelineAutoResumeHint", "settings.usageHeadline", "settings.usageHeadlineHint", "settings.contextFolders", "settings.contextFoldersHint", "settings.contextFolderAdd", "settings.contextFolderWritable", "settings.workspaceConfig", "settings.workspaceConfigHint", "settings.workspaceConfigExport", "settings.workspaceConfigImport"],
  },
] as const satisfies readonly SettingsSection[];

/** The id of any settings section. Derived, so it cannot drift from the array above. */
export type SettingsSectionId = (typeof SETTINGS_SECTIONS)[number]["id"];

export function sectionsInGroup(group: SettingsSection["group"]): readonly (typeof SETTINGS_SECTIONS)[number][] {
  return SETTINGS_SECTIONS.filter((section) => section.group === group);
}
