"use client";

import { useFormContext } from "react-hook-form";
import { fieldErrorMessage } from "./field-error";

/**
 * কোনো field এর error আলাদা জায়গায় দেখাতে।
 * Checkbox/Radio group এ প্রতিটা item এর নিচে না দেখিয়ে group এর শেষে একবার বসান।
 */
export function FormError({ name }: { name: string }) {
  const { formState: { errors } } = useFormContext();
  const error = fieldErrorMessage(errors, name);
  if (!error) return null;
  return <p id={`${name}-error`} role="alert" className="mt-1.5 text-sm text-red-500">{error}</p>;
}
