# Data Contract — `contract-id`

## Table, Owner Repository & Owners

- **Table(s):** `example_table`
- **Owner repository:** `main`
- **Owners:** `@owner`
- **DDL / Migration location:** `db/migrations/...` (the owning code repository remains the schema source of truth)

## Field & State Semantics

- Explain the business meaning of key columns, status/enum values, invariants, and time-zone or lifecycle assumptions.

## Read & Write Scenarios

- **Declared writers:** List writing repositories, paths, and when rows are inserted, updated, or deleted.
- **Declared readers:** List reading repositories, paths, sync/reporting jobs, and assumptions relied upon by consumers.

## Change Notification & Verification

- Document who must be notified before changing columns, semantics, or table names, and how compatibility is verified (migrations, backfill, tests, `ket scan`, `ket impact`).

## Pending Review Items

- Record unconfirmed consumers, known dynamic SQL / reporting dependencies outside static scan coverage, and provenance basis (`written` or `oral_recorded`).
