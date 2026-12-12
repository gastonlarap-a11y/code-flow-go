import { Input, type InputProps } from "@galarap/ui";
import { textFieldClass, type FieldLook } from "../../lib/ui/kitControls";

type TextFieldProps = Omit<InputProps, "className" | "size" | "onClear" | "clearLabel"> & {
  /** Which of CodeFlow's five field boxes to draw (`FieldLook` in `lib/ui/kitControls.ts`). */
  look: FieldLook;
  /** Layout for the box (`flex-1`, `w-48`, `font-mono`), merged with the look's own classes. */
  className?: string;
};

/**
 * `@galarap/ui`'s `Input` — the `<input>` inside a bordered box — drawn as one of CodeFlow's field
 * looks. Every other prop reaches the `<input>`: `value`, `onChange`, `ref`, `type`, `aria-label`.
 */
export function TextField({ look, className, ...props }: TextFieldProps) {
  return <Input {...props} className={textFieldClass(look, className)} />;
}
