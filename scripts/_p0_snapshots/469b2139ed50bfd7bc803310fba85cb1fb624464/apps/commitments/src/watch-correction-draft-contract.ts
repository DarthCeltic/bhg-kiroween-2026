export type ExactComparisonPathInput = {
  baseline: { id: string };
  comparison: { id: string };
  comparison_path?: string[];
};

export function hasExactComparisonPath(impact: ExactComparisonPathInput): boolean {
  const path = impact.comparison_path;
  return Array.isArray(path) && path.length >= 2 && path.length <= 64 &&
    path.every((item) => typeof item === "string" && item.length > 0) &&
    path[0] === impact.baseline.id && path[path.length - 1] === impact.comparison.id &&
    new Set(path).size === path.length;
}
