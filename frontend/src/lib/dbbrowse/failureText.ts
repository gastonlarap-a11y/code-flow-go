import { connectionRefusal } from "../dbml/connectionError";

/**
 * What the browser shows for a failed command: the driver's own words when the connection was
 * refused (`DB_CONNECTION_REFUSED: `, DBML-024 keeps the password out of them), else the message.
 */
export function failureText(error: unknown): string {
  const refusal = connectionRefusal(error);
  if (refusal !== null) return refusal;
  if (error instanceof Error) return error.message;
  return typeof error === "string" ? error : JSON.stringify(error);
}
