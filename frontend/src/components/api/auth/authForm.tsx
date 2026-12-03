import { useState, type ReactNode } from "react";
import { TriangleAlert } from "lucide-react";
import { VariableInput } from "../VariableInput";
import { RevealToggle } from "../RevealToggle";
import type { VariableContext } from "../../../lib/api/variables";

// The pieces every auth form is built from: one field, the label/control grid and a note.

/**
 * One auth field.
 *
 * The `{{variable}}` highlighting is the shared `VariableInput`, not a second implementation of
 * it. What this adds is masking: a mirror layer can't colour text that renders as dots, so a
 * secret stays a plain password input until the eye is clicked and only then becomes the real
 * highlighted field. Starting masked is the point — these are credentials, and this is the panel
 * that ends up on a screen share.
 */
export function AuthField({
  value,
  onChange,
  ctx,
  placeholder,
  secret = false,
  readOnly = false,
  ariaLabel,
}: {
  value: string;
  onChange: (value: string) => void;
  /** `null` turns the highlighting off; the field stays an ordinary input. */
  ctx: VariableContext | null;
  placeholder?: string | undefined;
  secret?: boolean;
  readOnly?: boolean;
  ariaLabel?: string;
}) {
  const [revealed, setRevealed] = useState(false);
  const masked = secret && !revealed;

  return (
    <div className="flex items-center rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] focus-within:border-[var(--cf-accent)]">
      {masked ? (
        <input
          type="password"
          value={value}
          disabled={readOnly}
          placeholder={placeholder}
          aria-label={ariaLabel}
          autoComplete="off"
          onChange={(e) => onChange(e.target.value)}
          className="min-w-0 flex-1 bg-transparent px-2 py-1.5 text-ui leading-5 text-[var(--cf-text)] outline-none placeholder:text-[var(--cf-text-muted)] disabled:cursor-not-allowed"
        />
      ) : (
        <VariableInput
          value={value}
          onChange={onChange}
          variableContext={ctx}
          disabled={readOnly}
          placeholder={placeholder}
          ariaLabel={ariaLabel}
          className="flex-1"
        />
      )}
      {secret && (
        <RevealToggle
          revealed={revealed}
          onToggle={() => setRevealed((on) => !on)}
          className="mr-1 shrink-0"
        />
      )}
    </div>
  );
}

export function Row({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <>
      <span className="pt-1.5 text-ui text-[var(--cf-text-muted)]">{label}</span>
      <div className="min-w-0">
        {children}
        {hint && <p className="mt-1 text-badge text-[var(--cf-text-muted)]">{hint}</p>}
      </div>
    </>
  );
}

export function Grid({ children }: { children: ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(90px,150px)_minmax(0,1fr)] items-start gap-x-3 gap-y-2">
      {children}
    </div>
  );
}

export function Note({ tone = "muted", children }: { tone?: "muted" | "warning"; children: ReactNode }) {
  const color = tone === "warning" ? "var(--cf-warning)" : "var(--cf-text-muted)";
  return (
    <p className="flex items-start gap-1.5 text-badge" style={{ color }}>
      {tone === "warning" && <TriangleAlert size={12} className="mt-0.5 shrink-0" />}
      <span>{children}</span>
    </p>
  );
}
