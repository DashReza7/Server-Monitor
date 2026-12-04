import { describe, expect, it } from "vitest";
import { withGaps } from "./chart-data";

describe("historical chart gaps", () => {
  it("breaks a line across an outage without inventing zero usage", () => {
    expect(
      withGaps(
        [
          [0, 25],
          [60000, 0],
          [300000, 40],
        ],
        60000,
      ),
    ).toEqual([
      [0, 25],
      [60000, 0],
      [120000, null],
      [300000, 40],
    ]);
  });
  it("preserves unavailable readings and real zero readings", () => {
    expect(
      withGaps(
        [
          [0, null],
          [60000, 0],
          [120000, 10],
        ],
        60000,
      ),
    ).toEqual([
      [0, null],
      [60000, 0],
      [120000, 10],
    ]);
  });
  it("supports empty and single-point histories", () => {
    expect(withGaps([], 60000)).toEqual([]);
    expect(withGaps([[0, 25]], 60000)).toEqual([[0, 25]]);
  });
});
