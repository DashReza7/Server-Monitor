// Keep chart gaps visible instead of implying measurements during an outage.
export function withGaps(
  points: [number, number | null][],
  step: number,
): [number, number | null][] {
  const output: [number, number | null][] = [];
  for (let i = 0; i < points.length; i++) {
    if (i > 0 && points[i][0] - points[i - 1][0] > step * 1.5)
      output.push([points[i - 1][0] + step, null]);
    output.push(points[i]);
  }
  return output;
}
