export function shippingCost(weightKg: number): number {
  if (weightKg <= 1) return 5;
  return 5 + (weightKg - 1) * 2;
}
