import type { Item } from "./cart";

// Appends without mutating the caller's array.
export function addItem(items: Item[], item: Item): Item[] {
  return [...items, item];
}
