const BASE = 5;

export function shippingCost(weightKg: number): number {
  if (weightKg <= 1) return BASE;
  return BASE + (weightKg - 1) * 2;
}
