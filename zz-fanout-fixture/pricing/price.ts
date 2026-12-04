export function applyDiscount(total: number, discount: { percent: number }): number {
  return total - (total * discount.percent) / 100;
}
