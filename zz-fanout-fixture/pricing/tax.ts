// rate is a fraction: 0.19 for 19 %.
export function addTax(total: number, rate: number): number {
  return total + total * rate;
}
