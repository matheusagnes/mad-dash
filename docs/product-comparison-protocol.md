# Small-business BI evaluation protocol

Prepared September 9, 2026. This is a test plan, not a completed study. No participant results or competitor timing have been collected. The website's fictional browser example is not a timed substitute for either product.

## Preparation

1. Select the mad-dash commit and Metabase release/edition. Record exact versions, license configuration, operating system, database engine and hardware. Separate installation timing from product tasks.
2. Use `examples/sales-dashboard/sales.csv` from this repository, also served by the website at `/examples/sales.csv`, in both products. It contains 36 fictional orders, one order per row, across June–August 2026. `total` is a BRL amount, `order_date` is ISO date, and the inclusion rule is exactly `status = paid`.
3. Verify the source data before each run. There should be 30 paid orders, total 14,130 BRL and an average of 471 BRL. August alone has 10 paid orders totaling 5,060 BRL. Recompute these totals from the CSV and flag any discrepancy before evaluating a product. These fixture expectations must remain synchronized with the website data.
4. Recruit participants only through an authorized channel. Record their prior experience with spreadsheets, BI and each product. Obtain consent before recordings and remove personal/customer data from any shared evidence.
5. Use fresh workspaces per participant. Counterbalance product order. Give the same task description and dataset; do not train one group more than the other. Define help rules before testing.

## Tasks and success criteria

| Task | Task prompt | Completion evidence |
|---|---|---|
| Import and first answer | Show paid sales, paid-order count and average order value across this file. | Saved dashboard, correct totals and the participant can explain the inclusion rule. |
| Explore visually | Show paid sales by month without writing SQL. Find the source rows for a seller in August. | Correct trend and identified rows; record every help intervention. |
| Return and share | Reopen the dashboard, read it on a phone and give an authorized colleague access. | Successful retrieval, readable results and the colleague can see only the intended content. |
| Customer embed | Display a published dashboard in a test app for customer A and customer B. | Record the embedding mode/edition. Verify each customer's known totals, query-parameter tampering, warm cache, expiry and logout behavior. A visible filter is not isolation evidence. |
| Repeat and update | Reuse the dashboard definitions in another workspace with a different connection, then update one indicator. | Correct references/results, list of manual edits, preserved customization and a documented recovery path. |

For embed tests, prepare a separate fixture with explicit customer identifiers and known disjoint records. Do not use the seller filter in the public website example as a customer-isolation test: all of that sample data is shipped to the browser.

## Record for every attempt

- Participant code, prior experience, product/version/edition, task and order.
- Start/end timestamps and active time; report interruptions separately.
- Completed / completed with help / failed / abandoned.
- Answer correctness, configuration errors, help count and manual steps.
- Participant's ease rating and one concrete reason in their own words.
- Evidence file or screenshot, with personal and credential content removed.

Report all attempts, including abandonment. Use medians and the distribution, not only the fastest demonstration. A small pilot supplies directional evidence; do not generalize it to all small businesses or integrations.

## Initial hypotheses, not promises

Investigate completion without help in at least 80% of moderated sessions, a useful CSV dashboard within five minutes after setup, and a verified starter integration within thirty minutes after installation. Revise these targets if the baseline shows a different level of effort. Do not publish the numbers as current product capabilities.

## Retention follow-up

With participant consent, check whether their own-data dashboard is consulted again within seven days and remains useful in week four. Record missed/irrelevant alerts, data-update effort and support requests. Do not send workspace SQL, result rows or customer records to external telemetry for this study.

## Publication gate

Before a public comparison, validate totals, reproduce failures, distinguish editions/embedding modes, date the sources and show the complete protocol and sample size. Obtain authorization for customer names, quotes and recordings. No winner is established by the current automated tests or this document.
