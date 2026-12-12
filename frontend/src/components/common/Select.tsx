import {
  Select as KitSelect,
  SelectContent as KitSelectContent,
  SelectGroup as KitSelectGroup,
  SelectGroupLabel as KitSelectGroupLabel,
  SelectItem as KitSelectItem,
  SelectTrigger as KitSelectTrigger,
} from "@galarap/ui";
import { useMemo, useRef, useState } from "react";
import {
  fitListAlign,
  SELECT_GROUP_LABEL_CLASS,
  SELECT_TRIGGER_CLASS,
  SELECT_TRIGGER_SIZE,
  selectItemClass,
  selectPopupClass,
} from "../../lib/ui/kitControls";

export interface SelectOption {
  value: string;
  label: string;
  disabled?: boolean;
}

export interface SelectGroup {
  /** Group heading shown above its options (like a native <optgroup>). */
  label: string;
  options: SelectOption[];
}

export type SelectItems = Array<SelectOption | SelectGroup>;

function isGroup(item: SelectOption | SelectGroup): item is SelectGroup {
  return (item as SelectGroup).options !== undefined;
}

/** All options flattened in display order — used to resolve the label of the current value. */
function flatten(items: SelectItems): SelectOption[] {
  const out: SelectOption[] = [];
  for (const item of items) {
    if (isGroup(item)) out.push(...item.options);
    else out.push(item);
  }
  return out;
}

/**
 * A drop-in replacement for a native `<select>`, on `@galarap/ui`'s `Select` (Base UI underneath):
 * a real element list, so the open menu can be themed — options highlight in a soft tint of the
 * user's accent color, which a native `<select>` cannot do. Supports flat and grouped options and
 * keyboard navigation with typeahead, and the list sits in a portal so a modal or a scroll container
 * never clips it. It opens below the trigger, or above when there is no room below. CodeFlow's look
 * comes from `lib/ui/kitControls.ts`.
 *
 * `fitOptions` is for a select used as a menu — a trigger that says the verb ("New", "Export") and
 * is only as wide as that word. Its list is then as wide as its longest option instead of as wide
 * as the trigger, which cut every option to the verb's width; it grows away from the nearer edge of
 * the window.
 */
export function Select({
  value,
  onChange,
  options,
  disabled = false,
  placeholder,
  size = "md",
  className = "",
  ariaLabel,
  fitOptions = false,
}: {
  value: string;
  onChange: (value: string) => void;
  options: SelectItems;
  disabled?: boolean;
  placeholder?: string;
  size?: keyof typeof SELECT_TRIGGER_SIZE | undefined;
  className?: string;
  ariaLabel?: string;
  /** The list is as wide as its longest option, never narrower than the trigger. */
  fitOptions?: boolean;
}) {
  const triggerRef = useRef<HTMLButtonElement>(null);
  // A list wider than its trigger grows away from the nearer edge of the window: decided on opening.
  const [fitAlign, setFitAlign] = useState<"start" | "end">("start");

  const flat = useMemo(() => flatten(options), [options]);
  // The trigger shows the option's label; Base UI reads it from `items`.
  const labels = useMemo(() => Object.fromEntries(flat.map((o) => [o.value, o.label])), [flat]);
  const selected = flat.some((o) => o.value === value);

  const onOpenChange = (open: boolean) => {
    const el = triggerRef.current;
    if (!open || !fitOptions || !el) return;
    setFitAlign(fitListAlign(el.getBoundingClientRect(), window.innerWidth));
  };

  const renderOption = (opt: SelectOption) => (
    <KitSelectItem
      key={`o-${opt.value}`}
      value={opt.value}
      disabled={opt.disabled}
      className={selectItemClass(opt.value === value, opt.disabled === true)}
    >
      {opt.label}
    </KitSelectItem>
  );

  return (
    <KitSelect
      // A value no option has shows the placeholder, as before: Base UI would print the raw value.
      value={selected ? value : null}
      onValueChange={(next) => {
        if (typeof next === "string") onChange(next);
      }}
      onOpenChange={onOpenChange}
      items={labels}
      disabled={disabled}
      modal={false}
    >
      <KitSelectTrigger
        ref={triggerRef}
        size={size}
        aria-label={ariaLabel}
        {...(placeholder === undefined ? {} : { placeholder })}
        className={`${SELECT_TRIGGER_CLASS} ${SELECT_TRIGGER_SIZE[size]} ${className}`.trim()}
      />
      <KitSelectContent
        alignItemWithTrigger={false}
        side="bottom"
        align={fitOptions ? fitAlign : "start"}
        className={selectPopupClass(fitOptions)}
      >
        {options.map((item) =>
          isGroup(item) ? (
            <KitSelectGroup key={`g-${item.label}`}>
              <KitSelectGroupLabel className={SELECT_GROUP_LABEL_CLASS}>{item.label}</KitSelectGroupLabel>
              {item.options.map(renderOption)}
            </KitSelectGroup>
          ) : (
            renderOption(item)
          ),
        )}
      </KitSelectContent>
    </KitSelect>
  );
}
