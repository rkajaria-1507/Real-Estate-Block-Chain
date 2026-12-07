# ADR 0004: Reports never say "verified"

- Status: Accepted (2 Dec 2026, Raghav; restated here)

## Context

Indian title is presumptive. A private company that tells a lender a title is
"verified" or "clear" takes on negligence liability without the narrow shield a
panel advocate has, and the first wrong green tick is a lawsuit (evidence memo,
sections 3 and 8).

## Decision

Reports state only what each source showed and when: "matched source X on
date Y", "does not match", "not found as of date". Every report ends with "This
is not a title opinion." Banned words are listed in doc 04, section 5.

## Enforcement

1. Report templates contain only the allowed sentence shapes.
2. A CHECK constraint on `report_finding.statement` rejects banned words, so
   even a template bug or manual note cannot store them.
3. API field names follow the same rule: `matchStatus`, never `verified`.

## Consequences

Marketing and sales copy must follow the same rule. Some buyers will want a
pass/fail answer; the memo's stop criteria say that if users insist on it, we
stop rather than give it.
