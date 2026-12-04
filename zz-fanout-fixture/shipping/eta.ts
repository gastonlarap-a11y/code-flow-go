export function etaDays(distanceKm: number): number {
  return Math.ceil(distanceKm / 400);
}
