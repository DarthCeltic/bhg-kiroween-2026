export type ContinuityTemporalVersion = {
  title: string;
  topic: string;
  validFrom: string;
  validUntil: string;
};

export type ContinuityTemporalItem = {
  id: string;
  kind: "note" | "plan";
  versions: ContinuityTemporalVersion[];
};

export type ContinuityTemporalReview = {
  topic: string;
  first: { id: string; kind: "note" | "plan"; title: string };
  second: { id: string; kind: "note" | "plan"; title: string };
  overlapFrom: string;
  overlapUntil: string;
};

export type ContinuityTemporalReviewResult = {
  items: ContinuityTemporalReview[];
  total: number;
  limit: number;
};

export const MAX_VISIBLE_CONTINUITY_REVIEWS = 50;

function windowsOverlap(first: ContinuityTemporalVersion, second: ContinuityTemporalVersion): boolean {
  const firstBeforeSecondEnds = !first.validUntil || !second.validFrom || first.validUntil >= second.validFrom;
  const secondBeforeFirstEnds = !second.validUntil || !first.validFrom || second.validUntil >= first.validFrom;
  return firstBeforeSecondEnds && secondBeforeFirstEnds;
}

function overlapStart(first: string, second: string): string {
  if (!first) return second;
  if (!second) return first;
  return first > second ? first : second;
}

function overlapEnd(first: string, second: string): string {
  if (!first) return second;
  if (!second) return first;
  return first < second ? first : second;
}

export function findContinuityTemporalReviews(items: ContinuityTemporalItem[]): ContinuityTemporalReviewResult {
  const reviews: ContinuityTemporalReview[] = [];
  let total = 0;

  for (let firstIndex = 0; firstIndex < items.length; firstIndex += 1) {
    const firstItem = items[firstIndex];
    const firstVersion = firstItem.versions.at(-1);
    if (!firstVersion?.topic.trim()) continue;
    const topicKey = firstVersion.topic.trim().toLowerCase();

    for (let secondIndex = firstIndex + 1; secondIndex < items.length; secondIndex += 1) {
      const secondItem = items[secondIndex];
      const secondVersion = secondItem.versions.at(-1);
      if (!secondVersion?.topic.trim() || secondVersion.topic.trim().toLowerCase() !== topicKey) continue;
      if (!windowsOverlap(firstVersion, secondVersion)) continue;

      total += 1;
      if (reviews.length >= MAX_VISIBLE_CONTINUITY_REVIEWS) continue;
      reviews.push({
        topic: firstVersion.topic.trim(),
        first: { id: firstItem.id, kind: firstItem.kind, title: firstVersion.title },
        second: { id: secondItem.id, kind: secondItem.kind, title: secondVersion.title },
        overlapFrom: overlapStart(firstVersion.validFrom, secondVersion.validFrom),
        overlapUntil: overlapEnd(firstVersion.validUntil, secondVersion.validUntil),
      });
    }
  }

  return { items: reviews, total, limit: MAX_VISIBLE_CONTINUITY_REVIEWS };
}
