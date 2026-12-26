# Connected accounts

mad-dash reads accounts of other services from time to time, and keeps the rows in tables
of the organization. Dashboards, embeds, public links, subscriptions, MCP and the assistant
use those tables like any others. This is about services; for databases, see
[connectors](connectors.md).

| Service | How it connects | What a person chooses |
|---|---|---|
| API (JSON) | an address, with or without a key | where the list is, the columns, the pages |
| CSV, XLSX, ODS and XLS at an address | [an address](#a-spreadsheet-at-an-address) of `https`, `http`, `sftp`, `ftps` or `ftp`, with or without a key | the sheet and the columns |
| Meta Ads | signing in to Facebook, only to read | the ad accounts, and how purchases and leads are counted |
| Instagram | signing in to Facebook, only to read | the professional profiles of the pages of the person |
| Facebook | signing in to Facebook, only to read | the pages |
| Google Ads | signing in to Google. Its permission also lets campaigns be changed (see [below](#credentials-and-network)) | the accounts, also the ones of a manager account |
| Google Analytics | signing in to Google, only to read | the properties of Google Analytics 4 |
| Google Search Console | signing in to Google, only to read | the sites |
| YouTube | signing in to Google, only to read | the channel |
| Threads | signing in to Threads, only to read | the profile |
| TikTok, Pinterest | signing in there, only to read | the profile |
| Microsoft Ads, Spotify Ads | signing in there. Their permission also lets campaigns be changed (see [below](#credentials-and-network)) | the ad accounts |
| LinkedIn (a page) | signing in there. Its permission also lets the page be changed (see below) | the pages that the person administers |
| Google Business Profile, Google Local Services | signing in to Google. Their permissions also let things be changed there (see below) | the places; the accounts of Google Ads |
| LinkedIn Ads, Pinterest Ads, X Ads | signing in there, only to read | the ad accounts |
| TikTok Ads | signing in there. What the app may do is chosen when it is registered, and mad-dash only makes the calls that read | the ad accounts |
| Kwai Ads | a credential that Kwai gives by e-mail | the ad accounts of the company or of the agency |
| ChatGPT Ads | a key that the person makes there, only to read | the ad account of the key |
| Hotmart, Kiwify, Eduzz | keys that the person makes there | the account of the keys |
| Shopify, WooCommerce | keys that the person makes in the store | the store |
| Nuvemshop | signing in there. What the app may do is chosen when it is registered, and mad-dash only makes the calls that read | the store |
| Olist ERP | signing in there, only to read | the company |
| RD Station CRM, RD Station Marketing | signing in there. Their permissions also let things be changed (see [below](#credentials-and-network)) | the account |
| Pipedrive, HubSpot CRM, Kommo, GoHighLevel | a token that the person makes there, only to read | the account of the token |
| Cardápio Web | signing in there. Its permission also lets orders be changed (see [below](#credentials-and-network)) | the restaurant that the owner chooses |
| Repediu | a credential that its team gives | the restaurants that turned the integration on |
| iFood | the client ID and the secret of an app that somebody registers there | the stores that allowed the app |
| CallRail, Twilio | a key that the person makes there | the account of the key |
| Ahrefs, Keyword.com | a key that the person makes there | the projects |
| Mailchimp, E-goi, Klaviyo, HubSpot Marketing | a key or a token that the person makes there | the account of the key |
| ActiveCampaign | the address of its API and a key | the account of the key |
| Phonetrack, GreatPages, NAMTAB, Leaper | the address and the key that its support gives | where each list is, as in an API (JSON) |
| Magazord | the address, the user and the password that its support gives | where each list is, as in an API (JSON): the service has no public description of its API |
| Airtable | a token that the person makes there, only to read | the base, the table and the columns |
| Google Sheets | signing in to Google, only to read | the spreadsheet, the sheet and the columns |

It is all tested against servers that imitate each service, with the answers of its own
documentation. None of it was tried with a real account by the project.

## Connect one

**Connected accounts → Connect an account**: choose the service, connect, look at the data,
and say where to keep it and how often to read it, from every hour to once a day. Nothing is stored
of the data before the last step. A column that looks personal, such as an email, is only
read when somebody checks it.

A service with its own page to sign in needs a registration there first. An administrator
does it once, in **Apps at the services**, which has the steps and the address to paste. The
person who installs mad-dash can also do it for every organization, with
[two settings](configuration.md#connected-accounts). For Google, an app that is still in
testing only takes the people that it lists, and its access ends after seven days;
`spreadsheets.readonly` needs the verification of Google when people of other companies sign in.

## Use a Google spreadsheet as a table

One sheet of a spreadsheet becomes one table, which is read again on a schedule:

1. In **Connected accounts → Connect an account**, choose *Google Sheets* and sign in. The permission is only to read.
2. Paste the address of the spreadsheet, as the browser shows it. It has to be one that the person who
   signed in can open. When the titles are not in the first row, say which one has them.
3. Choose the sheet in the list, and check what each column is: its title, its type, and whether it is
   personal. Dates, money and percentages come from the format of the cells.
4. Give the table a name, and say where to keep it and how often to read it, from every hour to once a day.

From then on it is a table like any other, for models, cards, filters, alerts and the assistant. Each time,
all of its rows take the place of the ones from before. Empty rows are left out, and so is a cell with an error of
a formula, such as `#DIV/0!`. A column that somebody adds to the sheet is told on the screen, and is only read
when it is chosen there. One that disappears stays without values, and is told too.

For another sheet of the same spreadsheet, connect it again with the same connection. For a file that is sent
once and not read again, see [spreadsheets](spreadsheet-imports.md). To keep the rows of a card *in* a
spreadsheet, see [tables in a spreadsheet or in BigQuery](sending-tables.md).

## Who may do what

- Only a person connects. A key of the API or a token of an agent cannot. A key may ask somebody
  outside to do it, with a [link](accounts-api.md).
- A connection is seen by who made it and by administrators. Nobody else chooses what is read
  through it: an editor of the tables renames an account, changes how often it is read, pauses
  it, stops reading personal columns and removes it, and cannot point it at another
  spreadsheet.
- The tables follow the access of their data source. It can be restricted when it is made.
- When the organization uses [rules of access](studio-row-security.md), only administrators see the connected
  accounts. A data source may have the accounts of many clients, and their names, their tables and
  the number of rows say what the rules hide.
- Everything about an account of another organization answers `resource.not_found`.

## What is in the tables

How a table is kept depends on what the service offers:

| | What a reading does |
|---|---|
| All of it | replaces the rows of the account by the ones that are there |
| By day | replaces the last days, which services still correct, and leaves the others |
| Only what changed | changes and adds rows by their key. **A row that was deleted there only leaves here at the complete reading, once a week** |
| Of the day | keeps the number of today, since the service does not say how it was |

A reading is made in parts, and each one is stored together with where it stopped. A server that stops in the
middle goes on from the last part, without a row twice or missing. **Read a period again** asks
for days that the service corrected. A column that the service stops sending is empty, and not
zero, and the screen says it.

Some numbers cannot be added up. Reach counts a person once, so the reach of two days is not the sum of
both, and a rate or a frequency of a month is not the average of its days. The [description of the
column](table-metadata.md) says what to do in its place, and a model, an X-ray or a kit made from the table leaves
them out of its sums and averages. Whoever writes a metric over one is not stopped.

When a service asks to wait, the reading goes on later by itself. When it refuses the
credential, the account shows **Needs to reconnect**, who connected it and the administrators
get one email, and the rows that were read stay. When somebody connects it again, its accounts are read
at once.

When a reading of the schedule fails for any other reason, who connected the account and the administrators get
one email too, and another one only if it stops again after it worked.

An account that is removed takes its rows with it, and the ones that were copied to the [lake](lake.md#connected-accounts).

## A spreadsheet at an address

The connector **CSV, XLSX, ODS, XLS** reads a file from time to time, as the [spreadsheets that people send](spreadsheet-imports.md)
are read, with the same limits of size, rows and columns. A file has two minutes to come.

| Address | How to sign in | The path |
|---|---|---|
| `https://`, `http://` | open, or with a key, as in an API | as in a browser |
| `sftp://` | a user with a password or with a private key | from the root of the server; `/~/` is the folder of the user |
| `ftps://` | open, or a user with a password | from the folder of the user; two bars (`ftps://server//data`) are for the root |
| `ftp://` | open. With a password, only inside of the network of the installation, when that is allowed | as in `ftps://` |

`ftps://` begins without encryption and asks for it before the password (`AUTH TLS`), or is encrypted from the start at
port 990. The certificate has to be valid. FTP only works in passive mode, and always with the server of the address, whatever
other one it names.

**The key of an SFTP server is kept the first time**, and is in the field of the connection. When the server shows another
one, nothing is sent to it, the reading stops and the account shows **Needs to reconnect**. Whoever knows that the server
changed erases the field, and the new key is kept. A new address of another server does that by itself. A private key cannot have a password of its own.

**A file that did not change is not read again.** The server says it by the `ETag`, or by the date and the size, and when it
says nothing the content is compared. The history of the account shows those readings with a note.

**What a file loses waits for a person.** A column that is gone, a value that does not fit in the type of its column and a
file without rows stop the reading, and the table stays as it was. **Check the columns**, in the account, shows the ones that
the file has now: saving them is the confirmation, and only then the old column goes away. A file that should be empty is read with
**Read a period again**. New columns are only listed, and stop nothing.

## A dashboard for each service

**Make dashboard**, in an account that was read already, makes the dashboard of its service: the numbers of
the period next to the ones of the period before, how they went by day, and what they are made of. It has a
filter for the period and one for the account, and what it makes are common models, cards and a draft, to
change and publish like any others. Another click opens the same one: what somebody changed is never written over.

There is one for each service whose tables are always the same: all but the API (JSON), Magazord and the other four that are filled in like it, the files, Google Sheets
and Airtable. The accounts of a service in the same data source share it. A rate is the sum of one column divided by the sum of the other, an average
position is weighed by the impressions, and what cannot be added up has a line for each account.

It is a [package](solution-packages.md) as the ones that go in a file, made by `backend/ready`.

## The accounts of a customer

`customerUlid`, when an account is connected to a new data source, says which [customer](customers.md) it is of.
The account, its tables and its dashboard are then of that customer: who does not work for it finds none of
them, and its own people see the dashboard when it is published, and not the account. The dashboard goes to a
collection of the customer.

## The assistant

The assistant and [agents](mcp.md) are told how each service counts: until when conversions arrive, what
cannot be added up, and why the detailed tables have less than the totals. In the chat it goes with a message
that speaks of a service that the person has an account of, `list_connected_accounts` has it in `guides`, and the
assistant of a public dashboard has the ones of its data sources.

## Advertising and social networks

- **The last days change.** A network goes on counting purchases of an ad for weeks, so the last
  days are read again each time: 28 or 30 of the ads, 12 of Google Analytics, and a few of the rest. `is_complete` is false
  in the days whose numbers are not whole yet: leave them out of a comparison.
- **A purchase is of one network.** The person chooses in how many days after the click or the view it still
  counts. Two networks may count the same purchase, so their sum is not the sales of the shop.
- **Reach is not added.** The same person is in two rows. `totals` has the reach of each day, and `performance` the one of each ad.
- **What the network does not give back is kept.** The followers of each day and the stories, which are gone from the
  network after a day, are read once a day or more: what happens while the account is paused is lost.
- **One currency for each data source.** Accounts in another one go to a data source of their own.
- **A number that the network took away is empty**, and not zero. The others go on, and the screen says which one is missing.
- **The small tables have less than the totals.** Google leaves out rare searches, and Google Analytics groups what is
  too much in "(other)" and hides what would show who somebody is. The `totals` of each one are whole, and the
  history of an account says in which readings that happened. Users are not added, like reach.
- **Google Ads** answers through the project of the app, which needs production access there. Without it, only test accounts answer.
- **YouTube, Threads, TikTok and Pinterest** count a post in two ways: `days` has what happened in each day, and `posts` the whole
  life of each one, on the day when it was published. TikTok only has the second. YouTube rounds the followers.
- **Pinterest** keeps 90 days. Connect it early: what was read before stays here.
- **Microsoft Ads** answers with a report that it takes a moment to make. It needs a developer token besides the app.
- **Spotify Ads** does not say the number of conversions of a day with fewer than five: the value stays empty.
- **LinkedIn** (a page) needs an app of its own, whose only product is the Community Management API. The numbers go back 12 months.
- **Google Business Profile** needs an approved project: Google reviews the request, and until then every request is refused as too many.
- **Google Local Services** has the leads and the campaigns of its own type. Name and phone of a lead are only read when somebody checks them.
- **LinkedIn Ads** asks to sign in again every 60 days, unless LinkedIn gave the app the way to renew.
- **Kwai Ads** gives a credential that ends in 360 days, and then somebody has to ask for another one by e-mail.
- **X Ads** has no purchases: the documentation of X does not say how they come. The first reading brings 90 days.
- **TikTok Ads** shows the accounts that the person marked while signing in. To add another one, connect again.
- The days of a page and of a profile begin at midnight in Los Angeles, as at Meta. The ones of an ad account
  are in its own time zone.

## The health of an ad account

Each ad account has a score from 0 to 100, made again after each reading. Fixed rules give it, and no language
model takes part: the same numbers always give the same score. **Connected accounts → Health** shows it with what each
rule found, the numbers behind it, the days that they are of, what to do, and which rules could not look and why.

| Rule | When it finds something | Severity |
|---|---|---|
| No ad is running | the account spent in the last 28 days, and nothing in the last 3 | high |
| The network counts no result | there is spend, a campaign that is after results, and none in 56 days | medium |
| The results stopped arriving | none in 7 days, at least 10 in the 21 before, and at least half of the usual spend | high |
| A campaign spends and brings no result | it spent what 3 results of the account cost | high |
| Each result costs more than before | 30% more than in the 28 days before, with 10 results in each period | medium, and high from 60% on |
| The results of a campaign cost twice the ones of the account | with at least 5 results and 10% of the spend | medium |
| Each click costs more than before | 40% more, with 100 clicks in each period, only in an account without results | medium |
| Fewer people click on a campaign | 30% fewer clicks per impression than in the 14 days before, with 5,000 impressions in each period and 10% of the spend | low |
| The results are worth less than the spend | with at least 10 results in 28 days | medium |
| The account spends much more than usual | 50% more in 7 days than in a week of the 3 before | low |

The score begins at 100. High takes 25 points away, medium 12 and low 5, up to 30 for each rule. **Too little to judge
is no score**, and not a zero: it takes 14 days read, with ads in the last 28. Only days whose numbers are whole count.

- **A result** is a conversion. When the network counted none in the period, it is a lead or a purchase. Messages and calls that
  the network does not count as one of these are not seen.
- **A campaign that is only after being seen**, by the objective that the network gives, is not judged by its results. Google, Microsoft, Kwai and Spotify give no
  objective, so all of their campaigns are.
- **X Ads** has no results, so only the rules about spend and clicks look at it.
- The score is in the tables too: `health` has the one of each day, and `health_findings` what is wrong now, in the
  language of the organization. Dashboards, PDFs, embeds, links, subscriptions, alerts and models use them like
  any others, and the dashboard of the service has both. Scores of two days or accounts are never added up.
- **Health** is for who may edit the content and see the account. `GET /api/v1/connectors/accounts/{account}/health` gives the same, and `check_ad_account` gives
  it to the assistant and to [agents](mcp.md), which explain it and never give the score.

- **What it finds may be mended from there**, in the accounts whose ads an administrator let people
  [change](ad-changes.md): the button opens a proposal, and a person confirms it.

Local Services has no totals by day, so it has no score.

## Shops and sales

- **`is_paid` says which sales count.** Each service has its own words for a sale that is paid, refunded or waiting,
  and they stay in `status` as they came. `is_paid` is true for the ones whose money the seller has.
- **Who bought is off.** Name, email, phone and document are only read when somebody turns each one on, and Shopify is
  not even asked for them before that.
- **An old sale changes.** It is paid, sent or refunded later. Shopify, WooCommerce and Nuvemshop say what changed. Of the
  others, the sales of the last 90 days are read again each time: a refund after that arrives with **Read a period again**.
- **Hotmart, Kiwify and Eduzz sell in many currencies.** `currency` has the one of each row: never add without it. What was left for you
  is in `net`, in the currency of `net_currency`.
- **Kiwify** does not document the unit of its amounts. In its examples they are cents, and they are read like that.
- **Shopify** only shows the orders of the last 60 days to an app without `read_all_orders`.
- **Eduzz** keeps one access for each app, so an app used somewhere else too makes both fail in turns.
- **iFood** counts an order only when it is concluded: `is_concluded`. `charges` has each fee and credit, and only the ones with
  `is_in_payout` change what is paid. `payouts` has balances and debts too, and `is_payout` is what reached the store. The reviews are not read:
  the pages about them ask who reads whether it is a robot, so nobody wrote this part from the documentation.
- **Cardápio Web and Repediu** add the sales up by themselves. The channels and the products of Cardápio Web go back 60 days, because the service
  only gives them one day at a time.
- **Phonetrack, GreatPages, NAMTAB and Leaper** publish no description of an API, on their sites or anywhere that a search finds. They are the API
  (JSON) with the name of the service, to fill in with what its support says.
- **Olist ERP** ends an access that nobody renews in a day. An installation that is off for longer has to connect again.

## CRM

- **`deals` and `contacts` are read by what changed.** A deal that was deleted there leaves here at the complete reading,
  once a week. A stage, a pipeline or a person that got another name shows the old one in the deals that did not change until then.
- **Names of people are off**, and so is the name of a deal, which is often the one of a customer. `owner` is
  somebody of the team, and is read: turn the column off in the model when it must not be seen.
- **`is_won` and `is_lost`** say the same in every CRM. `status` and `stage` have the words of each one.
- **`closed_at` is empty in an open deal.** HubSpot keeps the plan and the fact in one field: here the plan is `expected_close_date`.
- **The amounts of Pipedrive** are in the currency of each deal, in `currency`. HubSpot also gives them in the one of the
  account, which is `amount`.
- Pipedrive has a number of requests for each day. When they end, the reading goes on the day after.

## Email

- **`mailings` has a row for each email that was sent**, with the numbers that it has until now. The names are the same in
  every service: `recipients`, `delivered`, `unique_opens`, `unique_clicks`, `bounces`, `unsubscribes`.
- **`unique_opens` counts each person once in an email.** For the open rate of a period, divide the sum of it by the sum of
  `delivered`. Do not take the average of the rates. The mail apps that open every message on their own count here too.
- **An old email still changes.** The ones of the last 30 days are read again each time. ActiveCampaign and HubSpot are read
  whole, because an automation goes on sending an email long after it was made.
- **RD Station Marketing** shows the last 45 days to an account of the plan Pro, and has no statistics in the ones below it. In the plan
  Advanced, **Read a period again** brings the older ones. Its app is not the one of RD Station CRM.
- **Klaviyo** takes two reports in a minute and 225 in a day, so the first reading takes some minutes. `revenue` is of the event
  Placed Order, by the attribution of the account, and is empty in an account without it.
- **E-goi** has no list with the numbers: there is a request for each email.
- Nobody's address is read: these tables have no contacts.
- **Airtable** gives a field by its id, so a new name there changes nothing here. A date with a time is in UTC.

## Calls

- **CallRail** has a row for each call. The name and the phone of who called, and who answered, are only read when somebody checks them.
  Recordings and what was said are never read.
- **Twilio** has what each day cost, whole and for the main services. No message, number or call is read. Its days are in GMT.

## Positions in the search

- **Ahrefs** is paid for in units of the plan of the customer: each request about a site takes at least 50. Each account asks for
  three of them in each reading, once a day at most. The positions do not take any.
- **Keyword.com** and the positions of Ahrefs are a photo of each day, which begins when the account is connected.

## Credentials and network

Keys and tokens are encrypted with `APP_KEY`, and no answer, log, email or tool shows them.
What a service says about an error is never repeated: only its code is. To
change the address of a connection to another server, the key is asked again.

Addresses of the internal network are refused, also after a redirect and when a name changes
to one. `MD_CONNECTORS_PRIVATE_NETWORKS=true` allows them. A key or a password is only sent through `https`,
SFTP or FTPS, except to an internal address that was allowed.

Google Ads and Local Services, Microsoft Ads, Spotify Ads, the pages of LinkedIn, Google Business Profile, RD Station and Cardápio Web have no
permission only to read: the one that they give also lets things be changed there. mad-dash only reads. The
screen says so and asks the person to confirm before the login, and a request that is not in the closed list of the
service (`Asks` in its file of `backend/engine/connector`, by method and address) is refused before it leaves the server.
TikTok Ads, Nuvemshop, iFood and Kwai Ads have a list too: what their credential may do is chosen there, where mad-dash cannot see it.

What a service sends is data: a name with HTML is shown as text, and the assistant takes a name with an
instruction as a name.

## In the server

The scheduler looks for the accounts that are due each minute, and workers read them, so both
have to be running. The tables are SQLite files beside the ones of the
[spreadsheets](spreadsheet-imports.md), in `MD_SQLITE_ROOT`: put them in the backup.
