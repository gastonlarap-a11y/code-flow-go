import type { Item } from "./cart";

export function removeItem(items: Item[], sku: string): Item[] {
  const wanted = sku.trim();
  return items.filter((item) => item.sku !== wanted);
}
