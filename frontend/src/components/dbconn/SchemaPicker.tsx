import { useEffect, useState } from "react";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { TextField } from "../common/TextField";
import { failureText } from "../../lib/dbbrowse/failureText";
import { dbListSchemas } from "../../lib/ipc/commands";
import { useT } from "../../state/languageStore";
import type { DbSchemaInfo } from "../../types/domain";
import { isChecked, shownNames, toggle, type SchemaPick } from "./schemaPick";

type Listing = { status: "loading" } | { status: "ready"; schemas: DbSchemaInfo[] } | { status: "error"; error: unknown };

/**
 * The schemas a saved connection can read, each with how many tables it holds, to check the ones
 * the explorer and the importer read (26-db-browser.md DBB-015) — DataGrip's "Schemas" tab. Read
 * from the database when it appears; the pick is the caller's, saved by the caller.
 */
export function SchemaPicker({
  connectionId,
  pick,
  onChange,
  disabled = false,
}: {
  connectionId: string;
  pick: SchemaPick;
  onChange: (next: SchemaPick) => void;
  disabled?: boolean;
}) {
  const t = useT();
  const [listing, setListing] = useState<Listing>({ status: "loading" });
  const [filter, setFilter] = useState("");

  useEffect(() => {
    let current = true;
    dbListSchemas(connectionId).then(
      (schemas) => current && setListing({ status: "ready", schemas }),
      (error: unknown) => current && setListing({ status: "error", error }),
    );
    return () => {
      current = false;
    };
  }, [connectionId]);

  if (listing.status === "loading") {
    return <p className="py-2 text-badge text-[var(--cf-text-muted)]">{t("dbb.schemas.reading")}</p>;
  }
  if (listing.status === "error") {
    return (
      <p role="alert" className="py-2 text-badge text-[var(--cf-danger)]">
        {failureText(listing.error)}
      </p>
    );
  }

  const listed = listing.schemas.map((s) => s.name);
  const tables = new Map(listing.schemas.map((s) => [s.name, s.tables]));
  const needle = filter.trim().toLowerCase();
  const names = shownNames(listed, pick).filter((name) => needle === "" || name.toLowerCase().includes(needle));
  const checked = pick === "all" ? listed.length : pick.length;

  return (
    <div className="flex min-h-0 flex-col gap-2">
      <div className="flex items-center gap-2">
        <TextField
          look="card"
          type="search"
          className="min-w-0 flex-1"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          placeholder={t("dbb.schemas.filter")}
          aria-label={t("dbb.schemas.filter")}
        />
        <Button size="sm" variant="ghost" disabled={disabled} onClick={() => onChange("all")}>
          {t("dbb.schemas.all")}
        </Button>
        <Button size="sm" variant="ghost" disabled={disabled} onClick={() => onChange([])}>
          {t("dbb.schemas.none")}
        </Button>
      </div>
      <p className="text-badge text-[var(--cf-text-muted)]">
        {pick === "all" ? t("dbb.schemas.readingAll") : t("dbb.schemas.checked", { checked, total: listed.length })}
      </p>
      {names.length === 0 ? (
        <p className="py-2 text-badge text-[var(--cf-text-muted)]">
          {listed.length === 0 ? t("dbb.schemas.empty") : t("dbb.schemas.noMatches")}
        </p>
      ) : (
        <ul aria-label={t("dbb.schemas.title")} className="max-h-80 overflow-y-auto rounded-md border border-[var(--cf-border)] p-1">
          {names.map((name) => (
            <li key={name}>
              <label className="flex cursor-pointer items-center gap-2 rounded-md px-2 py-1 hover:bg-overlay-hover">
                <Checkbox checked={isChecked(pick, name)} disabled={disabled} onChange={() => onChange(toggle(pick, name, listed))} />
                <span className="min-w-0 flex-1 truncate font-mono text-ui text-[var(--cf-text)]">{name}</span>
                <span className="text-badge text-[var(--cf-text-muted)]">{t("dbb.schemas.tables", { count: tables.get(name) ?? 0 })}</span>
              </label>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
