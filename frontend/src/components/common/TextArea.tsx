import { Textarea, type TextareaProps } from "@galarap/ui";
import { textAreaClass, type FieldLook } from "../../lib/ui/kitControls";

type TextAreaProps = Omit<TextareaProps, "className" | "size"> & {
  /** Which of CodeFlow's five field boxes to draw (`FieldLook` in `lib/ui/kitControls.ts`). */
  look: FieldLook;
  /** Layout and resizing (`resize-y`, `font-mono`, `mt-2`), merged with the look's own classes. */
  className?: string;
};

/** `@galarap/ui`'s `Textarea` drawn as one of CodeFlow's field looks; every other prop reaches the element. */
export function TextArea({ look, className, ...props }: TextAreaProps) {
  return <Textarea {...props} className={textAreaClass(look, className)} />;
}
