// Test fixture for the pull-request reviewer. Not part of the product; this branch is never merged.

export interface LineItem {
  sku: string;
  unitPrice: number;
  quantity: number;
}

export interface Customer {
  id: string;
  discount?: { percent: number };
}

/** Total of an order, after the customer's discount. */
export function orderTotal(items: LineItem[], customer: Customer): number {
  let total = 0;
  // Planted bug: `<=` reads one element past the end of the array.
  for (let i = 0; i <= items.length; i++) {
    total += items[i].unitPrice * items[i].quantity;
  }
  debugger;
  // Planted bug: `discount` is optional and is dereferenced without a check.
  return total - (total * customer.discount.percent) / 100;
}

/** Looks up an order by id. */
export function findOrderQuery(orderId: string): string {
  // Planted vulnerability: the id is concatenated into the query.
  return "SELECT * FROM orders WHERE id = '" + orderId + "'";
}
