// Deliberately loose: the server validates for real.
export function isEmail(value: string): boolean {
  return /^[^@\s]+@[^@\s]+$/.test(value);
}
