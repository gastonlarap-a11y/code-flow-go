import { applyDiscount } from "../pricing/price";
import { cartTotal, type Item } from "../cart/cart";

export function orderSummary(items: Item[]): number {
  const total = cartTotal(items);
  return applyDiscount(total, 10);
}
