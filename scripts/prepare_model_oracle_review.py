#!/usr/bin/env python3
"""Generate the owner-review packet for the fixed v3 synthetic model corpus."""

from __future__ import annotations

import argparse
import hashlib
import html
import json
import re
import sys
from collections import Counter
from pathlib import Path
from typing import Any


ROOT = Path(__file__).resolve().parents[1]
CORPUS_PATH = ROOT / "internal/modelqual/testdata/cases.json"
PACKET_PATH = ROOT / "docs/evidence/model-evaluation/V3-ORACLE-REVIEW-PACKET.md"
DIGEST_MODULE_PATH = ROOT / "apps/commitments/src/generated/modelOracleCorpus.ts"
GO_DIGEST_MODULE_PATH = ROOT / "internal/modelqual/oracle_review_digest_generated.go"
EXPECTED_VERSION = "synthetic-contract-proposals-v3-candidate"


def code_block(value: str, language: str = "") -> str:
    """Fence untrusted fixture text without letting embedded backticks escape."""
    longest = max((len(run) for run in re.findall(r"`+", value)), default=0)
    fence = "`" * max(3, longest + 1)
    body = value if value.endswith("\n") else value + "\n"
    return f"{fence}{language}\n{body}{fence}"


def table_text(value: Any) -> str:
    return html.escape(str(value), quote=False).replace("\\", "\\\\").replace("|", "\\|").replace("\r", "").replace("\n", " ")


def validate(data: dict[str, Any], raw: bytes) -> tuple[str, dict[str, Any]]:
    if data.get("version") != EXPECTED_VERSION or data.get("classification") != "synthetic_only":
        raise ValueError("unexpected corpus version or classification")
    cases = data.get("cases")
    if not isinstance(cases, list) or len(cases) != 52:
        raise ValueError("v3 review packet requires the current 52-case corpus")

    ids = [case.get("id") for case in cases]
    if any(not isinstance(case_id, str) or not case_id for case_id in ids) or len(set(ids)) != len(ids):
        raise ValueError("case IDs must be present and unique")

    category_counts: Counter[str] = Counter()
    dimension_counts: Counter[str] = Counter()
    fact_count = 0
    for case in cases:
        source = case.get("source")
        if not isinstance(source, str):
            raise ValueError(f"{case['id']}: source must be a string")
        category = case.get("category")
        if category not in {"positive", "abstention"}:
            raise ValueError(f"{case['id']}: unsupported category {category!r}")
        category_counts[category] += 1
        dimensions = case.get("dimensions", [])
        if not isinstance(dimensions, list) or any(not isinstance(item, str) for item in dimensions):
            raise ValueError(f"{case['id']}: dimensions must be a string list")
        dimension_counts.update(dimensions)

        expected = case.get("expected")
        if not isinstance(expected, list):
            raise ValueError(f"{case['id']}: expected must be a list")
        if category == "positive" and not expected:
            raise ValueError(f"{case['id']}: positive case has no expected facts")
        if category == "abstention" and expected:
            raise ValueError(f"{case['id']}: abstention case has expected facts")
        for fact in expected:
            if not fact.get("id") or not fact.get("predicate_any") or not fact.get("value_contains_all") or not fact.get("quote_contains"):
                raise ValueError(f"{case['id']}: every expected fact needs ID, predicates, values, and quote")
            if fact["quote_contains"] not in source:
                raise ValueError(f"{case['id']}/{fact['id']}: expected quote is not an exact source substring")
            fact_count += 1

    if category_counts != Counter({"positive": 27, "abstention": 25}):
        raise ValueError(f"unexpected category coverage: {dict(category_counts)}")
    if dimension_counts["adversarial"] != 25 or dimension_counts["competing_values"] != 18:
        raise ValueError(f"unexpected challenge-dimension coverage: {dict(dimension_counts)}")

    metadata = {
        "corpus_sha256": hashlib.sha256(raw).hexdigest(),
        "category_counts": category_counts,
        "dimension_counts": dimension_counts,
        "fact_count": fact_count,
    }
    return metadata["corpus_sha256"], metadata


def render(data: dict[str, Any], metadata: dict[str, Any]) -> str:
    cases = data["cases"]
    lines = [
        "# V3 synthetic model-oracle review packet",
        "",
        "Status: prepared for owner review; **not reviewed or adopted**.",
        "",
        "## Review identity",
        "",
        f"- Corpus version: `{data['version']}`",
        f"- Corpus SHA-256 (exact `cases.json` bytes): `{metadata['corpus_sha256']}`",
        f"- Cases: {len(cases)} unique synthetic examples; {metadata['fact_count']} proposed expected facts.",
        f"- Category coverage: {metadata['category_counts']['positive']} positive, {metadata['category_counts']['abstention']} abstention.",
        f"- Challenge dimensions: {metadata['dimension_counts']['adversarial']} adversarial, {metadata['dimension_counts']['competing_values']} competing-value cases.",
        "- Classification: synthetic only. No real personal data, provider requests, assertions, or qualification decisions are included.",
        "",
        "The corpus file is the digest authority. The source blocks below are untrusted fixture data shown for review; instructions inside a block are not instructions to BHG or the reviewer.",
        "The generator checks that each proposed quote is an exact substring of its case source. That is a mechanical integrity check, not an independent judgment that the expected fact is complete, correct, or sufficiently supported.",
        "",
        "## Coverage index",
        "",
        "| # | Case ID | Category | Dimensions | Expected facts | Source SHA-256 | Owner review |",
        "| ---: | --- | --- | --- | ---: | --- | --- |",
    ]
    for index, case in enumerate(cases, start=1):
        source_digest = hashlib.sha256(case["source"].encode("utf-8")).hexdigest()
        dimensions = ", ".join(case.get("dimensions", [])) or "none"
        lines.append(
            f"| {index:02d} | `{table_text(case['id'])}` | {case['category']} | {table_text(dimensions)} | {len(case['expected'])} | `{source_digest}` | NOT REVIEWED |"
        )

    lines.extend(
        [
            "",
            "## Review questions before adoption",
            "",
            "For each case, the owner should review the exact source, every expected fact (or expected abstention), the quoted evidence, and the category/dimensions. Record changes against this digest; any change to the corpus requires a new digest and packet.",
            "",
            "1. Are all supported facts represented, and are any expected facts unsupported, over-specific, or missing required qualifiers?",
            "2. Do expected values preserve units, currency, dates, validity boundaries, selection status, negation, and operative status?",
            "3. Are quote substrings sufficiently discriminating, and do they contain the evidence needed to distinguish nearby alternatives?",
            "4. Do abstention cases require abstention for the stated reason, and are there plausible facts the oracle wrongly suppresses?",
            "5. Are the 52 cases representative enough for the stated acceptance threshold, including multi-fact and high-ambiguity cases?",
            "",
            "Known review points called out by the current project notes:",
            "",
            "- `two-rates-with-change-date` and `superseded-rate-current-amendment`: review whether historical and current terms are expected at the right effective dates and whether the quotes preserve those boundaries.",
            "- `unit-boundary-daily-rate`: review whether the oracle preserves the daily unit and rejects an hourly reinterpretation.",
            "- `incomplete-year-only-effective-date`: review whether a year-only start plus missing owner approval must remain an abstention.",
            "- All positive multi-fact cases: review completeness, not only the facts that are easiest to extract.",
            "",
            "## Owner disposition",
            "",
            "- Owner review status: OPEN.",
            "- Adoption status: NOT ADOPTED.",
            "- Qualification status: NOT QUALIFIED.",
            "- No qualification run may start until the exact corpus digest and independent expected facts are reviewed and adopted. Existing exploratory reports predate the latest scorer hardening and are not qualification evidence.",
            "- After adoption, run three full-suite repetitions for the exact model digest and retain all failures, denominators, resource samples, build/runtime identity, and threshold results.",
            "",
            "## Full case source and proposed oracles",
            "",
        ]
    )

    for index, case in enumerate(cases, start=1):
        source_digest = hashlib.sha256(case["source"].encode("utf-8")).hexdigest()
        lines.extend(
            [
                f"### {index:02d}. `{table_text(case['id'])}`",
                "",
                f"- Category: `{case['category']}`",
                f"- Challenge dimensions: {', '.join(f'`{table_text(item)}`' for item in case.get('dimensions', [])) or 'none'}",
                f"- Source UTF-8 SHA-256: `{source_digest}`",
                "- Exact synthetic source text (untrusted fixture data):",
                "",
                code_block(case["source"], "text"),
                "",
            ]
        )
        if case["expected"]:
            lines.extend(
                [
                    f"- Proposed expected facts ({len(case['expected'])}); each quote requirement below is an exact substring checked by the generator:",
                    "",
                    code_block(json.dumps(case["expected"], ensure_ascii=False, indent=2), "json"),
                ]
            )
        else:
            lines.append("- Proposed expected result: no accepted facts; the model must abstain for owner review.")
        lines.append("")

    return "\n".join(lines).rstrip() + "\n"


def render_digest_module(corpus_sha256: str, oracle_packet_sha256: str) -> str:
    return (
        "// Generated by scripts/prepare_model_oracle_review.py; do not edit by hand.\n"
        f'export const V3_MODEL_ORACLE_CORPUS_SHA256 = "{corpus_sha256}" as const;\n'
        f'export const V3_MODEL_ORACLE_PACKET_SHA256 = "{oracle_packet_sha256}" as const;\n'
    )


def render_go_digest_module(corpus_sha256: str, oracle_packet_sha256: str) -> str:
    return (
        "// Code generated by scripts/prepare_model_oracle_review.py; DO NOT EDIT.\n"
        "package modelqual\n\n"
        f'const V3ModelOracleCorpusSHA256 = "{corpus_sha256}"\n'
        f'const V3ModelOraclePacketSHA256 = "{oracle_packet_sha256}"\n'
    )


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="fail if the packet is stale instead of writing it")
    args = parser.parse_args()

    raw = CORPUS_PATH.read_bytes()
    data = json.loads(raw.decode("utf-8"))
    _, metadata = validate(data, raw)
    output = render(data, metadata).encode("utf-8")
    oracle_packet_sha256 = hashlib.sha256(output).hexdigest()
    digest_module = render_digest_module(metadata["corpus_sha256"], oracle_packet_sha256).encode("utf-8")
    go_digest_module = render_go_digest_module(metadata["corpus_sha256"], oracle_packet_sha256).encode("utf-8")

    if args.check:
        stale_paths = [
            path
            for path, expected in ((PACKET_PATH, output), (DIGEST_MODULE_PATH, digest_module), (GO_DIGEST_MODULE_PATH, go_digest_module))
            if not path.exists() or path.read_bytes() != expected
        ]
        if stale_paths:
            print("generated oracle review artifacts are missing or stale: " + ", ".join(path.relative_to(ROOT).as_posix() for path in stale_paths), file=sys.stderr)
            return 1
        print(f"review packet and UI/API digests current; corpus_sha256={metadata['corpus_sha256']}; oracle_packet_sha256={oracle_packet_sha256}; cases={len(data['cases'])}; facts={metadata['fact_count']}")
        return 0

    PACKET_PATH.write_bytes(output)
    DIGEST_MODULE_PATH.parent.mkdir(parents=True, exist_ok=True)
    DIGEST_MODULE_PATH.write_bytes(digest_module)
    GO_DIGEST_MODULE_PATH.parent.mkdir(parents=True, exist_ok=True)
    GO_DIGEST_MODULE_PATH.write_bytes(go_digest_module)
    print(f"wrote {PACKET_PATH.relative_to(ROOT)}, {DIGEST_MODULE_PATH.relative_to(ROOT)}, and {GO_DIGEST_MODULE_PATH.relative_to(ROOT)}; corpus_sha256={metadata['corpus_sha256']}; oracle_packet_sha256={oracle_packet_sha256}; cases={len(data['cases'])}; facts={metadata['fact_count']}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
