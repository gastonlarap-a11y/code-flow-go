import { type ReactNode } from "react";
import { Select } from "../common/Select";
import { CUSTOM_MODEL } from "./modelOptions";
import { useT } from "../../state/languageStore";
import type { AiModelOption } from "../../lib/aiProviders";
import { TextField } from "../common/TextField";

/** A model picker: default option → option list → custom id. Fully controlled; the parent owns
 * the choice + custom-text buffer (so provider switches reload cleanly) and the `options` list
 * (the CLI's live models when available, else the curated fallback). What the options are, and how
 * a stored id maps onto them, lives in `modelOptions.ts`. */
export function ModelField({
  options,
  choice,
  custom,
  defaultLabel,
  customHint,
  customPlaceholder,
  size,
  onChoice,
  onCustom,
}: {
  options: AiModelOption[];
  choice: string;
  custom: string;
  defaultLabel: string;
  /** Per-provider "where to find the ID" note, shown under the custom input. */
  customHint?: ReactNode;
  customPlaceholder?: string;
  size?: "sm" | "md";
  onChoice: (v: string) => void;
  onCustom: (v: string) => void;
}) {
  const t = useT();
  return (
    <>
      <Select
        value={choice}
        size={size}
        onChange={onChoice}
        options={[
          { value: "", label: defaultLabel },
          ...options.map((opt) => ({ value: opt.id, label: opt.labelKey ? t(opt.labelKey) : (opt.label ?? opt.id) })),
          { value: CUSTOM_MODEL, label: t("settings.modelCustom") },
        ]}
      />
      {choice === CUSTOM_MODEL && (
        <>
          <TextField
            look="settings"
            value={custom}
            onChange={(e) => onCustom(e.target.value)}
            placeholder={customPlaceholder ?? "model ID"}
            className="mt-1.5 font-mono"
          />
          {customHint && <p className="mt-1 text-body leading-snug text-[var(--cf-text-muted)]">{customHint}</p>}
        </>
      )}
    </>
  );
}
