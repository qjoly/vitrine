---
title: "RFC-042: Move CI to ephemeral runners"
---

# Move CI to ephemeral runners

Our static CI runners drift, fill up and cost about six engineer-hours a week to babysit. We propose autoscaled, single-use runners: 35% cheaper, no manual cleanup, and a smaller blast radius for leaked secrets.

> [!NOTE]
> **Template.** Replace the sample content below with your own decision. Keep the structure: summary, context, options, recommendation, risks, next steps.

**Status** Proposed, decision due March 12, 2026 · **Owner** Platform team · **Reviewers** Security, Developer Experience, Finance

## TL;DR

- Replace the 14 long-lived runners with Kubernetes pods created per job.
- Keep a shared build cache so cold starts stay under 15 seconds.
- Saves ~€1,400/month and removes the Monday cleanup ritual.

## Context

Since January, 23 pipeline failures were caused by runner state rather than code: full disks, stale caches, leftover containers. Each incident takes 15–40 minutes to diagnose because it is not reproducible locally.

```mermaid
flowchart LR
  PR([Pull request]) --> Q[Job queue]
  Q --> R1[Runner pod]
  Q --> R2[Runner pod]
  R1 --> C[(Build cache)]
  R2 --> C
  R1 -.-> X[Destroyed after job]
  R2 -.-> X
```

## Options

| Option | Cost / month | Cold start | Ops effort | Reversible |
|---|--:|--:|---|---|
| A. Static runners + nightly reset | €4,100 | 0 s | Medium | Yes |
| B. One VM per job | €3,250 | 45 s | Low | Yes |
| **C. Pods + shared cache** | **€2,700** | **12 s** | **Low** | **Yes** |

**A** treats the symptom: state still accumulates during the day. **B** is clean but the 45-second boot adds up to ~9 developer-hours a week across the org. **C** gives B's isolation with a cold start most people won't notice.

## Recommendation

Adopt **option C**, rolled out team by team over three weeks, with static runners kept as a fallback until the end of the quarter.

> [!TIP]
> Teams can opt in early by adding `runs-on: ephemeral` to their pipeline.

## Risks

> [!WARNING]
> Jobs that rely on Docker-in-Docker need a rootless builder. Six repositories are affected; the migration guide covers them.

- **Cache poisoning** — the shared cache is keyed by lockfile hash and is read-only for forks.
- **Capacity spikes** — the autoscaler caps at 60 pods; queued jobs beyond that wait, as today.
- **Cost drift** — monthly budget alert at €3,000.

## Next steps

- [x] Cost estimate validated with Finance
- [ ] Security review of the cache permissions — *Security, Feb 20*
- [ ] Pilot with Payments and Search teams — *Platform, Feb 24*
- [ ] Go / no-go at the steering committee — *March 12*[^1]

[^1]: Steering committee meets every second Thursday; the agenda closes two days before.
