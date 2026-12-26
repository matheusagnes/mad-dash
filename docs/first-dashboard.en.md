---
title: "Your first sales dashboard"
description: "Import a CSV, review field mapping and publish a dashboard with checkable numbers."
lang: en
---

# Your first sales dashboard

[Watch the recording](media/tutorials/first-dashboard.mp4) · [English captions](media/tutorials/first-dashboard.en.vtt) · [Legendas em português](media/tutorials/first-dashboard.pt-BR.vtt). The video has no audio; complete steps follow below.

By the end, you will have an editable dashboard showing **30 paid orders, BRL 14,130.00 in sales and BRL 471.00 average order value**. You do not need to write SQL.

Use a local evaluation installation and an account allowed to create analyses. The temporary demo lets you edit its ready sample; importing spreadsheets requires your own installation. Installation time is separate from the steps below.

## 1. Prepare a small spreadsheet

Download the [sales CSV](../examples/sales-dashboard/sales.csv). Its 36 fictional orders cover June–August 2026, with paid, pending and cancelled orders. Each row is one order. Amounts are already in BRL; no currency conversion takes place.

In your installation, open **First steps → Upload a spreadsheet: Excel, ODS or CSV**. After onboarding, you can also import from **Data → Connections**.

Choose `sales.csv` and review these types:

- `order_date`: date in `YYYY-MM-DD` format.
- `total`: number without a currency symbol.
- `seller`, `channel` and `status`: text.
- `order_id`: order identifier; preserve text when identifiers have leading zeros.

Use a new table. The recording uses `sales`; another name works if you select that table in the next step. Review before uploading. For XLSX, choose the worksheet containing the table.

## 2. Continue to the Sales kit

After **Your data is ready**, choose **Business kits**. You can also open **Home → Business kits** later.

Choose **Sales**, confirm the imported table and connection, and map:

- **Sale date** → `order_date`.
- **Sale value** → `total`.
- **Channel, seller or category** → `seller`.
- **Status filter** → `status`.
- **Included status** → `paid`, exactly as written in the file.
- **Currency** → `BRL`.

Name the dashboard **Company sales**. Currency selection controls presentation; it does not convert amounts from another currency.

## 3. Review the definitions before generating

Validate the mapping, read which rows each indicator includes, and create the editable dashboard.

The kit includes all imported history. Verify **30 paid orders**, **BRL 14,130.00** in sales and **BRL 471.00** average order value. August in the monthly chart must total **BRL 5,060.00**. The website’s smaller example starts in August, so its headline differs from the three-month total.

Pending and cancelled orders must be excluded. If results differ, check the included status, value column and selected table. Do not change a definition merely to match an expected number.

## 4. Publish a version

The kit opens the dashboard editor. Each analysis remains editable. Review the results, select **Publish**, inspect the confirmation and publish the version.

Publishing a layout and granting external access are separate actions. The dashboard stays in your workspace until you configure sharing, permissions or integration. Layout publication time is also separate from data freshness.

## 5. Return and repeat with your own data

Reopen the dashboard from the library or Home’s recent items. Check it on a phone. For a recurring spreadsheet, review a replacement of the existing table to preserve analyses instead of creating a new connection every time.

First define what a row represents in your own data. If orders have multiple line items, consolidate orders before using order count and average order value. Sales value is not profit: this example does not deduct costs, taxes, returns or discounts absent from `total`.

If the date column is missing from the mapper, check its imported type. If amounts became text, normalize decimal separators and review the preview. If upload succeeded but its next action failed, look for the imported table before uploading again.

References: [business kits](business-kits.md), [recurring spreadsheets](spreadsheet-imports.md), [installation](self-hosting.md) and [temporary demo](public-demo.md).
