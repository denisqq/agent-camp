# SQL projection scale review

The PostgreSQL/SQLite backend PR was reviewed with 100,000 short documents in a
single space using PostgreSQL 16 in a local Docker container and SQLite on the
same host. These are diagnostic timings, not production latency guarantees.

## Fixed findings

- **P1: SQLite FTS updates scanned the corpus.** `space` and `id` are FTS5
  UNINDEXED columns. Each old per-document delete scanned the virtual table,
  making a full rebuild quadratic. Version 2 gives documents an explicit integer
  primary key, aligns FTS rowids, and looks them up via UNIQUE(space,id). The
  integer key remains stable through VACUUM. Existing projections upgrade in one
  transaction, retaining checkpoints. Full-space deletion also uses rowids.
- **P2: PostgreSQL grep sorted all candidates.** The old path index used the
  database collation while queries requested C collation and an ID tie-break.
  The replacement index matches (space,path COLLATE "C",id COLLATE "C").
- **P2: PostgreSQL projection and control import used a round trip per row.**
  Projection writes now use multi-row upsert/delete, with incremental batches
  capped at 128 revisions or approximately 1 MiB of content (one document can
  exceed that threshold). Full rebuild pages contain at most 128 records, with the same approximate
  1 MiB flush threshold while reading their revisions.
  Control import uses the same row/byte batch limits. Atomic commit and watermark
  publication are preserved. Repeated revisions within a PostgreSQL batch collapse
  to the final record state.
- **P2: Search snippets were generated for skipped offset rows.** A materialized
  PostgreSQL page selects and ranks results before ts_headline processes only the
  returned page. The plan previously evaluated headlines for offset+limit rows,
  with additional worker lookahead under a parallel plan.

PostgreSQL sync now relies on per-space checkpoint row locks rather than a
process-wide mutex, allowing unrelated spaces to use the connection pool.
SQLite retains its single-writer serialization.

## Measurements

| Operation on 100,000 documents | Before | After |
| --- | ---: | ---: |
| SQLite: 10 missing FTS row lookups | 1,475 ms | 1.27 ms |
| PostgreSQL: common grep, offset 1,000, 21 rows (EXPLAIN ANALYZE) | 119 ms | 3.37 ms |

The PostgreSQL grep plan changed from parallel sequential scan + top-N sort over
100,000 candidates to an ordered index scan reading 1,021 rows. A rare FTS term
matched 10 rows through the GIN bitmap index (0.27 ms in EXPLAIN ANALYZE).

A separate end-to-end projection fixture measured:

| Operation | SQLite | PostgreSQL |
| --- | ---: | ---: |
| Load 100,000 documents in one transaction | 17.6 s | 14.6 s |
| Rare phrase search (10 hits) | 1.56 ms | 16.2 ms |
| Common phrase, offset 1,000 | 623 ms | 115 ms |
| Rare literal grep | 109 ms | 88.4 ms |
| Common literal grep, offset 1,000 | 1.87 ms | 4.53 ms |

The fixtures insert directly into the projection to isolate SQL costs; they do
not measure object-store traversal, S3 latency, ACL filtering, concurrent users,
long documents, or cold disks. One warm run is insufficient for p95 estimates.

## Reproduce

With a disposable PostgreSQL test URL (see [PostgreSQL tests](../internal/DEVELOPMENT.md#postgresql-tests)):

```bash
CAMP_PERF_DOCUMENTS=100000 go test -v -count=1 ./camp-server/index -run TestLargeProjection
```

Ordinary tests cover old SQLite schema upgrades, independently assigned legacy
FTS rowids, VACUUM, reopen, repeated revisions in a batch, migration rollback,
concurrent checkpoint updates, and consistent search snapshots. The scale test
is opt-in; CI continues to run the normal contract suites for both backends.

## Remaining costs

- Literal substring grep uses strpos/instr. Rare/no-match queries can scan all
  documents in a space. A B-tree cannot index arbitrary substrings. No new
  extensions or changed matching semantics were introduced.
- Ranking a term that matches most documents still visits and sorts many
  candidates. GIN helps selective queries; a sequential scan for a ubiquitous
  term is a valid PostgreSQL plan.
- Deep offset pagination repeats ranking/scanning. The current cursor API and
  authorization coverage contract are preserved.
- A full rebuild holds one transaction and reads all source revisions. Run
  large rebuilds as an explicit indexing job; object-store cost still matters.
- SQLite schema upgrade rebuilds the disposable projection and needs temporary
  disk space. Allow for maintenance time and preserve the index file until the
  transactional upgrade succeeds.

References: [SQLite FTS5](https://www.sqlite.org/fts5.html),
[PostgreSQL index ordering](https://www.postgresql.org/docs/16/indexes-ordering.html),
[index collations](https://www.postgresql.org/docs/16/indexes-collations.html),
[text search](https://www.postgresql.org/docs/16/textsearch-controls.html), and
[bulk loading](https://www.postgresql.org/docs/16/populate.html).
