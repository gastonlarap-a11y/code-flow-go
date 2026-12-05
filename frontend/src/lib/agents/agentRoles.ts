import type { TranslationKey } from "../i18n/translations";
import { STEP_ROLES } from "./pipelines";

type StepRole = (typeof STEP_ROLES)[number];

const ROLE_LABEL: Record<StepRole, TranslationKey> = {
  developer: "settings.sddRoleDeveloper",
  backend: "settings.sddRoleBackend",
  frontend: "settings.sddRoleFrontend",
  qa: "settings.sddRoleQa",
  architect: "settings.sddRoleArchitect",
  reviewer: "settings.sddRoleReviewer",
  security: "settings.sddRoleSecurity",
  lead: "settings.sddRoleLead",
};

/** The role a pipeline's step asks for, when `role` names one — as the backend matches it (TASK-011). */
const stepRoleOf = (role: string): StepRole | undefined => {
  const wanted = role.trim().toLowerCase();
  return STEP_ROLES.find((known) => known === wanted);
};

/** Whether an agent with this role stands in for a role of the board's pipelines (TASK-011). */
export const isStepRole = (role: string) => stepRoleOf(role) !== undefined;

export interface AgentRoleOption {
  value: string;
  /** Absent for a role written before the list existed: it is shown as it was written. */
  labelKey?: TranslationKey;
}

/**
 * What an agent's role can be: none, or one of the roles a pipeline's step asks for. A role
 * written as free text before the list existed stays choosable, so opening the editor never
 * rewrites it.
 */
export function agentRoleOptions(current: string): AgentRoleOption[] {
  const options: AgentRoleOption[] = [
    { value: "", labelKey: "settings.sddRoleNone" },
    ...STEP_ROLES.map((role) => ({ value: role, labelKey: ROLE_LABEL[role] })),
  ];
  // "Reviewer" matches the reviewer role in the backend but is not the option's value.
  if (current !== "" && !options.some((option) => option.value === current)) options.push({ value: current });
  return options;
}
