---
title: "Incident review · Search latency spike"
---

# Search slowed to a crawl for 47 minutes on December 3

Search p95 latency rose from 180 ms to 2.4 s and 6% of queries timed out. A cache eviction change in the morning's deploy made busy search nodes drop hot index segments and read them back from disk on every query. Rolling it back restored normal latency at 15:41 UTC. No data was lost.

**Severity** SEV-2 · **Duration** 47 min · **Incident lead** Sam Okafor · **Status** Resolved, 3 of 6 actions done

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
| 14:31 | Eviction change starts rolling out |
| 14:54 | Change on all 12 search nodes |
| 15:02 | Latency alert fires |
| 15:09 | Incident declared, Sam leads |
| 15:21 | Memory pressure on 4 nodes |
| 15:34 | Eviction change identified |
| 15:41 | Rollback complete |

## Root cause

The change lowered the cache's memory ceiling from 70% to 55% of the node, to leave room for a new indexing job. On the four nodes holding the largest workspaces, the hot segments no longer fit: every query evicted a segment that the next query needed.

```mermaid
flowchart LR
  D["Cache ceiling<br>cut to 55%"] --> E["Hot segments<br>evicted"]
  E --> R["Segments read<br>from disk"]
  R --> L["p95 latency<br>x13"]
  L --> T["Clients<br>retry"]
  T --> R
```

The retries turned a slow node into an overloaded one: query volume doubled between 15:05 and 15:20.

## Contributing factors

- **No per-node memory view.** The search dashboard averages memory over the cluster, which looked healthy at 61%.
- **The change looked harmless.** It was reviewed as a configuration tweak; nobody load-tested it with production-sized workspaces.
- **Retries without backoff** in the web client doubled the load once latency rose.

## What went well

- The alert fired eight minutes after the change reached every node, and the incident was declared seven minutes later.
- Support had a status page update out at 15:14, before the first customer email.

## Action items

| Action | Owner | Due | Status |
|---|---|---|---|
| Per-node memory panels on the search dashboard | Sam Okafor | Dec 13 | Done |
| Load test cache changes against the three largest workspaces | Sam Okafor | Dec 18 | In progress |
| Exponential backoff for search retries in the web client | Tom Becker | Dec 11 | Done |
| Alert on cache eviction rate, not only latency | Sam Okafor | Dec 20 | To do |
| Capacity alert when a node's hot set exceeds 80% of its cache | | | To do |
| Add "cache and memory" to the change review checklist | Tom Becker | Dec 9 | Done |

> [!TIP]
> The per-node panels are live: open the search dashboard and pick **Memory by node**.
