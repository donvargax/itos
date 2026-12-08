---
status: accepted
date: 2026-12-07
---

# Mutation is report-only: no surviving or uncovered mutant fails a push or the nightly

## Context and Problem Statement

Should a surviving or uncovered mutant fail an item, a pull request, a CI run or the nightly?

Asked as q-108, about T-342.

## Considered Options

- Report only: mutants still run and survivors are warnings (chosen)
- Keep a survivor or an uncovered changed line failing the push and the nightly

## Decision Outcome

No (the person, 2026-11-30: "let's switch it"). Mutation testing is report-only everywhere: it keeps running and printing what it finds, but nothing fails on a surviving or uncovered mutant. In a 20-item sample of agent work, mutation repairs cost about 0.75M fresh tokens and each found a weak assertion but no product bug, and red-first evidence already shows each new test fails without its change. Reviewed after a few weeks of reports: if no survivor pointed at a real defect, mutation is dropped.

### Consequences

Narrows the blocking proof of ADR-0044, ADR-0049 and ADR-0057 to a report. In this repository the push proof and both nightly mutation steps run through tools/bin/nightly-survivors, which turns survivors alone into one GitHub warning each and exit 0, and neither asks for strict coverage (T-342, widening q-107). A run that fails for another reason (a failing baseline, a crash, a stale exception, an interrupted run) still fails.
