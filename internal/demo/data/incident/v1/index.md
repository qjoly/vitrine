---
title: "Incident review · Search latency spike"
---

# Search slowed to a crawl for 39 minutes on December 3

Search p95 latency rose from 180 ms to 2.4 s and 6% of queries timed out. Memory pressure on a third of the search nodes pushed hot index segments out of the cache. Rolling back the morning's deploy restored normal latency at 15:41 UTC. No data was lost.

> [!NOTE]
> **Draft.** Written from the incident channel and the dashboards. The root cause and the action items come after Thursday's review meeting.

**Severity** SEV-2 · **Duration** 39 min · **Incident lead** Sam Okafor · **Status** Resolved, analysis in progress

## Impact

| Signal | Normal | Worst minute |
|---|--:|--:|
| Search p95 latency | 180 ms | 2,410 ms |
| Queries timed out | < 0.1% | 6.2% |
| Support tickets | 2 a day | 31 |

Every workspace was affected. Saved searches and the API's `/search` endpoint failed the same way; the rest of the product was unaffected.

## Timeline (UTC)

| Time | What happened |
|---|---|
| 15:02 | Latency alert fires (p95 above 800 ms for 5 minutes) |
| 15:09 | Incident declared, Sam leads |
| 15:21 | Memory pressure on 4 of 12 nodes |
| 15:34 | Morning deploy suspected |
| 15:41 | Rollback complete, latency normal |

## What we know so far

- Latency rose on the four nodes holding the largest workspaces first, then spread as queries were retried.
- The nodes were not out of memory: they were evicting index segments and reading them back from disk on every query.
- The only change that day was the morning deploy of the search service.

## Next steps

- [ ] Review meeting with Platform and Core, Thursday 10:00
- [ ] Root cause and contributing factors
- [ ] Action items with owners and dates
