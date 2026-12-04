import type { Item } from "./cart";

export function countItems(items: Item[]): number {
  return items.reduce((n, item) => n + item.quantity, 0);
}
