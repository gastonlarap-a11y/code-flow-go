import { useEffect, useState } from "react";
import { ModelField } from "./modelPicker";
import { CUSTOM_MODEL, customModelPlaceholder, modelOptionsFor, parseModel } from "./modelOptions";
import { useAiModelsStore } from "../../state/aiModelsStore";

/**
 * A model chosen from an engine's own list instead of typed from memory: what the engine says it
 * has, or the built-in list when it says nothing, with "custom" left for an id neither knows.
 *
 * `value` is the model's id, "" for the default the caller names in `defaultLabel`. With no
 * `engine` there is no list to offer, and the default and a custom id are the two choices.
 */
export function EngineModelField({
  engine,
  value,
  onChange,
  defaultLabel,
  size = "md",
}: {
  engine: string;
  value: string;
  onChange: (model: string) => void;
  defaultLabel: string;
  size?: "sm" | "md";
}) {
  const listed = useAiModelsStore((s) => s.byProvider[engine]);
  useEffect(() => {
    if (engine) void useAiModelsStore.getState().ensure([engine]); // never rejects: a failed listing is an empty one
  }, [engine]);
  const options = engine ? modelOptionsFor(engine, listed) : [];
  const parsed = parseModel(
    value,
    options.map((option) => option.id),
  );
  // Asked for by the person, and kept while the field is still empty: an id that is not listed
  // shows the field by itself.
  const [typing, setTyping] = useState(false);

  return (
    <ModelField
      options={options}
      choice={typing ? CUSTOM_MODEL : parsed.choice}
      custom={typing ? value : parsed.custom}
      defaultLabel={defaultLabel}
      customPlaceholder={customModelPlaceholder(engine, "model ID")}
      size={size}
      onChoice={(choice) => {
        setTyping(choice === CUSTOM_MODEL);
        if (choice !== CUSTOM_MODEL) onChange(choice);
      }}
      onCustom={(id) => onChange(id.trim())}
    />
  );
}
