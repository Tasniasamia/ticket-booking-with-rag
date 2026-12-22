import { get, type FieldError, type FieldErrors } from "react-hook-form";

/** Safe message extraction — avoids TS2339 on get(errors, name)?.message */
export function fieldErrorMessage(
  errors: FieldErrors,
  name: string,
): string | undefined {
  const err = get(errors, name) as FieldError | undefined;
  return typeof err?.message === "string" ? err.message : undefined;
}
