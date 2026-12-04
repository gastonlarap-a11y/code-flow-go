import type { Item } from "./cart";

export function removeItem(items: Item[], sku: string): Item[] {
  return items.filter((item) => item.sku !== sku);
}
