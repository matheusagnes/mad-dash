---
title: "Deliver a useful dashboard inside your ERP"
description: "Define paid sales and receivables, check the numbers and repeat the setup for the next customer."
lang: en
---

# Deliver a useful dashboard inside your ERP

Start with a question your customer asks every week: **how much did we sell, who
contributed, and what balance remains to collect?** This task connects preparation,
business kits, customer access and rollout. Use the [sales example](first-dashboard.en.md)
to evaluate the experience before connecting a customer's database.

## Agree on the answer before building the chart

Choose one row per order for sales and one row per invoice for receivables. If the
ERP exports order line items, aggregate them first or the order count and average
will be wrong. Record which date, value and statuses belong in each indicator.

- **Paid sales:** use the chosen value and include exactly the agreed paid status.
  Sales value does not automatically subtract returns, taxes or costs.
- **Average sale:** average of non-null order values after the filters. Missing
  values do not count in the average's denominator.
- **Outstanding balance:** remaining invoice balance after partial payments.
  The receivables kit includes positive balances. To label a result overdue, also
  apply and document a due-date cutoff; the kit does not infer one.
- **Goal:** choose an explicit period and target. The demo's fixed August 2026
  target is illustrative, not a recommendation for your business.

Give each definition a reader-friendly source label. New kits show their generated
explanations before creation; review them after editing calculations.

## Build and reconcile the first dashboard

Import the [fictional sales CSV](../examples/sales-dashboard/sales.csv) or connect
an authorized read-only database source. In **Business kits**, choose Sales, map
date/value/seller/status and include `paid` for this fixture. Choose BRL explicitly.
Validate, read the proposed cards and create the editable draft.

Without an added date filter, the fixture's paid sales total is **BRL 14,130**.
With an August 2026 filter it is **BRL 5,060 across 10 orders**, average **BRL 506**.
The [first-dashboard guide](first-dashboard.en.md) gives the complete reproducible
steps. Currency selection formats values; it does not convert them.

For customer data, compare at least one period and one seller with the ERP's own
source report. Investigate differences in granularity, date, status and nulls
before publishing. Publish only after the chosen case reconciles.

## Choose the customer boundary

If each customer has a separate database, create the appropriate organization
and source, then reuse a [solution package](solution-packages.md). Map destination
connections and review dependencies before applying. Template reuse does not copy
credentials or establish customer access automatically.

For a shared-table embedded report, use a parameter that participates in every
query and lock it in the token issued by the authenticated ERP backend. Follow the
[two-customer React walkthrough](customer-embed.en.md) or the
[Laravel integration](laravel-embed.en.md). The six-row integration fixture has a
different purpose and totals: **200 for A and 100 for B**.

Studio organization permissions, Studio row policies and locked embed parameters
are separate controls. Match the control to how the customer actually accesses
the report; a hidden visual filter is not an access boundary.

## Hand over a small, repeatable result

Ask the intended reader to find the latest paid-sales total, change the period
and explain one indicator using **About this analysis**. Record where they need
help. Repeat the same package in a second test workspace and compare both results.

Configure only useful [alerts or deliveries](notifications.md), then verify the
first delivery. Delegated [operational monitoring](operational-monitoring.md) can
help your team inspect connection, freshness and delivery issues for authorized
workspaces. Agree who owns corrections, updates and backups. This guide prepares
the workflow; it does not constitute a customer usability study or a public rollout.
