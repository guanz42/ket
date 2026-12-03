# Data Contract — `contract-id`

## Table, Owner Repository & Owners

- **Table(s):** `example_table`
- **Owner repository:** `main`
- **Owners:** `@owner`
- **DDL / Migration location:** `db/migrations/...` (the owning code repository remains the schema source of truth)

## Field & State Semantics

- **Ownership & isolation key:** Specify how rows are scoped to a tenant, workspace, or purchase instance (especially when a shared template/snapshot table lacks a direct `tenant_id` column and must be joined through an owning table).
- **Unique keys & 1:N cardinality:** Record primary/unique keys and any 1:N relationships (e.g. multiple active child rows per parent snapshot) so read queries avoid `LEFT JOIN` row duplication and inflated `COUNT(*)`.
- **Actual stored enum/status values:** Record the exact values persisted in the database (including case sensitivity and empty/null values), verified against production queries rather than code comments or constants alone.
- **Timestamp column precision & `NULL` semantics:** Note each key time column's DDL precision (`DATETIME` vs `DATETIME(3)`/`DATETIME(6)`), timezone assumptions, and whether `NULL` means permanent/unbounded or missing.
- **Soft-delete & coexistence rules:** Explain soft-delete flags (`is_delete = 0` vs timestamp), whether deleted rows can coexist with active rows or retained child resources, and how locks/preflight checks must treat them.

## Read & Write Scenarios

- **Declared writers:** List writing repositories, paths, and when rows are inserted, updated, or deleted.
- **Declared readers:** List reading repositories, paths, sync/reporting jobs, and assumptions relied upon by consumers.

## Change Notification & Verification

- Document who must be notified before changing columns, semantics, or table names, and how compatibility is verified (migrations, backfill, tests, `ket scan --runtime-only`, `ket impact`).

## Pending Review Items

- Record unconfirmed consumers, known dynamic SQL / reporting dependencies outside static scan coverage, and provenance basis (`written` or `oral_recorded`).
