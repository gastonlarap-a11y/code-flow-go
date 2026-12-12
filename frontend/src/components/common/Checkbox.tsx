import { Checkbox as KitCheckbox } from "@galarap/ui";
import { CHECKBOX_CLASS } from "../../lib/ui/kitControls";

interface CheckboxProps {
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
  className?: string;
}

/**
 * `@galarap/ui`'s checkbox — Base UI's: a focusable `role="checkbox"` element with a hidden native
 * input beside it — drawn as CodeFlow's (`CHECKBOX_CLASS` in `lib/ui/kitControls.ts`).
 *
 * Keyboard focus, screen readers and "click the label text to toggle" keep working: Base UI names
 * the control after a `<label>` that wraps it, and a click on that label reaches the hidden input.
 * `className` is for layout (`mt-1`) and is merged with the box's own classes.
 */
export function Checkbox({ checked, onChange, disabled, className = "" }: CheckboxProps) {
  return (
    <KitCheckbox
      checked={checked}
      onCheckedChange={(next) => onChange(next)}
      disabled={disabled}
      className={className ? `${CHECKBOX_CLASS} ${className}` : CHECKBOX_CLASS}
    />
  );
}
