import { expect, test } from "vitest";

import { getDurationUnit } from "./duration";

test("picks the largest unit that keeps the longest duration at two or more", () => {
  expect(getDurationUnit(2 * 3600e9).unit).toBe("h");
  expect(getDurationUnit(90 * 60e9).unit).toBe("min");
  expect(getDurationUnit(90e9).unit).toBe("s");
  expect(getDurationUnit(1.5e9).unit).toBe("ms");
  expect(getDurationUnit(0).unit).toBe("ms");
});
