import { useEffect } from "react";
import { ArrowUpCircle, CircleCheck, RefreshCw, TriangleAlert } from "lucide-react";
import { Button } from "../common/Button";
import { Select } from "../common/Select";
import { GroupCard } from "./GroupCard";
import { useAgentCliStore, type AgentCliMode } from "../../state/agentCliStore";
import { useT } from "../../state/languageStore";
import type { AgentCliStatus } from "../../types/domain";
import type { TranslationKey } from "../../lib/i18n/translations";

const METHOD_LABELS: Record<string, TranslationKey> = {
  npm: "agentCli.method.npm",
  "brew-cask": "agentCli.method.brew",
  "brew-formula": "agentCli.method.brew",
  native: "agentCli.method.native",
};

/**
 * The agents' CLIs and their updates (CLI-005): what each runs, where it was installed from, the
 * latest its installer offers, and what the app does about it on its own.
 */
export function AgentCliUpdates() {
  const t = useT();
  const mode = useAgentCliStore((s) => s.mode);
  const setMode = useAgentCliStore((s) => s.setMode);
  const statuses = useAgentCliStore((s) => s.statuses);
  const checking = useAgentCliStore((s) => s.checking);
  const updating = useAgentCliStore((s) => s.updating);
  const check = useAgentCliStore((s) => s.check);
  const updateAll = useAgentCliStore((s) => s.updateAll);

  // A look, not an update: opening Settings is not asking for one.
  useEffect(() => {
    void check(true);
  }, [check]);

  const installed = statuses.filter((cli) => cli.installed);
  const outdated = installed.filter((cli) => cli.outdated && cli.can_update);

  return (
    <GroupCard icon={ArrowUpCircle} title={t("agentCli.title")} subtitle={t("agentCli.subtitle")}>
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <Select
          value={mode}
          onChange={(value) => void setMode(value as AgentCliMode)} // The options are exactly the three modes.
          options={[
            { value: "auto", label: t("agentCli.mode.auto") },
            { value: "notify", label: t("agentCli.mode.notify") },
            { value: "off", label: t("agentCli.mode.off") },
          ]}
          ariaLabel={t("agentCli.mode")}
          size="sm"
        />
        <Button variant="ghost" size="sm" icon={RefreshCw} pending={checking} onClick={() => void check(true)}>
          {t("agentCli.check")}
        </Button>
        {outdated.length > 0 && (
          <Button variant="primary" size="sm" icon={ArrowUpCircle} pending={updating !== null} onClick={() => void updateAll()}>
            {t("agentCli.updateAll")}
          </Button>
        )}
      </div>
      {installed.length === 0 ? (
        <p className="text-ui text-[var(--cf-text-muted)]">{checking ? t("requirements.checking") : t("agentCli.none")}</p>
      ) : (
        <ul className="divide-y divide-[var(--cf-border)]">
          {installed.map((cli) => (
            <CliRow key={cli.id} cli={cli} />
          ))}
        </ul>
      )}
    </GroupCard>
  );
}

function CliRow({ cli }: { cli: AgentCliStatus }) {
  const t = useT();
  const updating = useAgentCliStore((s) => s.updating);
  const update = useAgentCliStore((s) => s.update);
  return (
    <li className="flex flex-wrap items-center gap-2 py-2 first:pt-0 last:pb-0">
      <span className="text-body font-medium text-[var(--cf-text)]">{cli.name}</span>
      <span className="font-mono text-badge text-[var(--cf-text-muted)]">{cli.version || "?"}</span>
      <span className="text-badge text-[var(--cf-text-muted)]">{t(METHOD_LABELS[cli.method] ?? "agentCli.method.native")}</span>
      <span className="ml-auto flex items-center gap-2">
        {cli.outdated ? (
          <span className="text-badge font-medium text-[var(--cf-warning)]">{t("agentCli.newer", { version: cli.latest ?? "" })}</span>
        ) : cli.latest !== null ? (
          <span className="flex items-center gap-1 text-badge text-[var(--cf-success)]">
            <CircleCheck size={10} aria-hidden />
            {t("agentCli.upToDate")}
          </span>
        ) : (
          cli.self_updating && <span className="text-badge text-[var(--cf-text-muted)]">{t("agentCli.selfUpdating")}</span>
        )}
        {cli.can_update && (
          <Button
            variant={cli.outdated ? "secondary" : "ghost"}
            size="sm"
            pending={updating === cli.id}
            disabled={updating !== null && updating !== cli.id}
            onClick={() => void update(cli.id)}
          >
            {t("agentCli.update")}
          </Button>
        )}
      </span>
      {cli.other_installs.length > 0 && (
        <p role="note" className="flex w-full items-start gap-1.5 text-badge text-[var(--cf-warning)]">
          <TriangleAlert size={11} aria-hidden className="mt-0.5 shrink-0" />
          <span className="break-all">
            {t("agentCli.otherInstalls", { path: cli.path, others: cli.other_installs.join(", ") })}
          </span>
        </p>
      )}
    </li>
  );
}
