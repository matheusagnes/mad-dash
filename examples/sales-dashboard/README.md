# A first sales dashboard

This fictional dataset is the source for the website's interactive sales example and its downloadable CSV. It is safe to use in a fresh local evaluation workspace; it contains no customer information.

Each of the 36 rows is one order. `order_date` is an ISO date, `total` is a numeric BRL amount, and `seller`, `channel` and `status` are text. The dashboard's inclusion rule is exactly `status = paid`; pending and cancelled orders stay in the file for verification.

## Build it in mad-dash

1. Sign in as an editor or administrator and upload `sales.csv` through the first-steps checklist or Connections. Use a new table named `sales_example`; verify column types before importing.
2. Open Home → Business kits, select Sales and the imported table.
3. Map date to `order_date`, value to `total`, category to `seller`, and status to `status`. Enter `paid` as the exact status and choose BRL as currency.
4. Review the mapping and create the dashboard. The kit includes all history: expect **30 paid orders**, **BRL 14,130.00** total and **BRL 471.00** average order value. August's monthly value is **BRL 5,060.00** across ten paid orders.
5. Check the results and mobile layout, then publish when ready to share. Publishing and external sharing are separate actions.

Sales value is not profit or net accounting revenue: taxes, costs and returns are not deducted. The sample has one row per order; consolidate line items first if adapting your own data.

The website example defaults to August, while the newly generated kit includes all three months. The example is a browser-only illustration, not a Studio session or customer-isolation test. Reproduce its filters explicitly in your actual analysis when comparing subsets.

See [business kits](../../docs/business-kits.md), [spreadsheet imports](../../docs/spreadsheet-imports.md) and the [comparison protocol](../../docs/product-comparison-protocol.md).
