import type { Item } from "./cart";

export function countItems(items: Item[]): number {
  return items.reduce((count, item) => count + item.quantity, 0);
}
