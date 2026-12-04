export function isEmail(value: string): boolean {
  return /^[^@\s]+@[^@\s]+$/.test(value);
}
