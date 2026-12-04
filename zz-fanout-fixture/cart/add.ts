import type { Item } from "./cart";

export function addItem(items: Item[], item: Item): Item[] {
  return [...items, item];
}
