const KM_PER_DAY = 400;

export function etaDays(distanceKm: number): number {
  return Math.ceil(distanceKm / KM_PER_DAY);
}
