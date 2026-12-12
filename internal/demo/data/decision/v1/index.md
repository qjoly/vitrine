---
title: "Decision: bill API usage by volume"
---

# Bill API usage by volume, starting with new contracts in February

Seats pay for people, but a growing share of our cost comes from machines calling the API. We propose to keep
seat pricing as it is, include the first million API requests each month, and bill the rest in three volume
tiers. Nine customers in ten would see no change; the year-one impact is about **+€540k** of net revenue.

> [!IMPORTANT]
> Decision needed at the leadership sync on **December 18**, so that sales can quote it from January.

## Why now

- 4% of accounts send 61% of API requests, and they pay the same per seat as everyone else.
- API infrastructure cost grew 9% a month since July, twice as fast as revenue
  (see the [November business review]({{url:business-review}})).
- Two enterprise prospects asked for a usage-based offer in their RFP this quarter.

## Options

| Option | Year-one net impact | Main risk |
|---|--:|---|
| A. Keep seats only | €0 | Margin keeps eroding on API-heavy accounts |
| B. Raise the seat price by 10% | +€410k | Every customer pays more, including light users |
| **C. Seats plus usage tiers** (recommended) | **+€540k** | 118 accounts pay more, a few of them a lot more |

## The proposal

| Monthly API requests | Price |
|---|--:|
| First 1M | Included |
| 1M to 10M | €0.040 per 1,000 |
| 10M to 50M | €0.025 per 1,000 |
| Above 50M | €0.015 per 1,000 |

Seats stay at €29. Accounts under one million requests a month (91% of customers) pay exactly what they pay today.

## Impact model

| | Year one |
|---|--:|
| Gross uplift from the 118 affected accounts | +€850k |
| Churn among them, assumed at 3.4% a month | −€310k |
| **Net** | **+€540k** |

The churn assumption is the rate we saw after the 2024 price change. It is deliberately pessimistic.

## Open questions

- [ ] Grandfathering: do contracts signed before February 1 keep seat-only pricing until renewal?
- [ ] Can billing meter requests per workspace, or only per account?
- [ ] Do we offer an annual commitment discount on usage?
