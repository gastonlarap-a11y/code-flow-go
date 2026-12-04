const CENTS = 100;

export function roundMoney(value: number): number {
  return Math.round(value * CENTS) / CENTS;
}
