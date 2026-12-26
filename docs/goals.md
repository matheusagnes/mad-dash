# Goals

A goal says what the organization wants of one number of a [model](semantic-layer.md) in each year,
month or day: 100 of revenue in December, no more than 40 of expenses, never less than 10 in
stock. It is written once, under **Goals**, and every chart that uses it follows.

A number that is only for one chart can still be [typed in the chart](charts.md#goals-and-trend-lines).

## Writing one

A goal has a name, a metric, the date that says which period a row is of, and what is wanted:

| | The number should | Example |
|---|---|---|
| **Reach it** (`reach`) | get there, or pass it | sales |
| **Do not pass it** (`limit`) | stay at it or under it | expenses |
| **Do not go below it** (`minimum`) | never be less | stock |

Then type the values in the grid, by year, month or day, or bring them from a spreadsheet: `.xlsx`
or `.csv`, with a header, the period in the first column and the value in the second one. Months may
be written as `2026-12`, `12/2026` or as a date in them. What was read goes to the grid, where
somebody looks at it and saves it, and the rows that were left out are listed with the reason.
Nothing is saved before that.

A year without a value of its own is the sum of its twelve months, and a month or a quarter the sum of its
parts, when **all** of them are there and the metric adds up. Eleven months are not the goal of a
year, and the goal of a year says nothing about each month.

## A goal for each one

**A value for each** gives a number of its own to every branch, person who sells or customer: choose the
field of the model that says whose a row is. A connection with
[one database for each customer](customers.md#one-database-for-each-customer) also has **Customer**, because no
field says it there. In the page of the goal, **Goal of** chooses whose values are in the grid, and a third
column of the spreadsheet says whose each one is.

The number of **everything together** is written apart, and is not the sum of the others. A card uses the
one that is of its rows:

| The card has | Its goal |
|---|---|
| all the rows | the one of everything together |
| a filter of the dashboard, or of its own, that leaves some of them | the one of what is left, or the sum when the metric adds up and each one has a number |
| a row for each one, as sales by branch | the one of each row |
| only a part of the rows, because of who reads it | the one of that part, and it hears of no other |

So somebody who sells sees their own goal, and the [people of a customer](customers.md) the goal of
that customer, in the same card. They are not in the list of goals, which is for who reads all the rows. Of a goal by
customer, a member only hears the numbers of the customers that they work for.

## How each one is doing

**Goals** shows for each goal the period of today: the value, the goal, what is expected by now, what
there will be in the end at this pace, and the state. It is the month, when there is a goal for this
month; or else the year, or the day. Each goal is asked by itself when it comes into view, with the
same cache and the same rules about rows as a card, so a slow data source does not hold the list.

## In a chart

- **A line, or a column of a table.** In **Preferences › Goals**, choose the goal under **Where the
  goal comes from**. Each month of a chart by month gets the goal of that month, and a table gets the
  same **% of the goal** column that it has for any other goal. The chart has to be of the model and
  the metric of the goal, by year, quarter, month, week or day.
- **A gauge that follows the calendar.** In **Data › Period goal**, choose the goal and **this year**,
  **this month** or **today**, in the timezone of the organization. In January it is about January without anybody touching it.

A gauge with a goal, of the organization or typed, says how it is doing:

- **Expected by now** is the goal in equal parts for each day, with today: for 100 in a month of
  30 days, on day 15 it is 50. Today is not over, so a goal is only **behind the pace** when the value
  is less than what was expected until yesterday: a day that begins at zero is not late.
- A sum of a period without rows yet is zero. When there are rows and none of them has its number, the sum
  is not known, and the card says that it has nothing to show.
- **At this pace** is what there will be in the end if the days to come are like the ones that
  passed. It waits for 3 days, or for a tenth of a longer period (37 days of a year), and until then nothing is
  "about to pass the limit": one expense on the first day says nothing about the others.
- And the state: on pace, behind the pace, reached or missed; within the limit, about to pass it or
  over it; above or below the minimum.

An average or a percentage does not add up along the days, so it has a state and neither of the two
numbers.

## When a goal is left out

A goal is for **all** the rows. The card says that it left one out, and still shows its own
numbers, when:

- a filter of the dashboard keeps only some of the rows, and the goal has no number for them. The date is fine;
- the chart is by something else than the periods that the goal has;
- the period has no value;
- somebody who may [not read all the rows](studio-row-security.md) opens it, unless the goal has a number for the
  part that they read. They do not see it in the list of goals either.

In a [public link or an embedded dashboard](embedding.md), goals are only shown when whoever makes the
link says so: `"goals": true` in the request, off by default. A visitor is not told that there was
one.

## Being told

An [alert](notifications.md#when-a-goal-changes) of a gauge can wait for the state of the goal to change. It sends one message for each change, and not one for each check.

## When it ends

A goal can write in a [timeline](timelines.md#the-end-of-a-goal) whether each month and each year was met, with the number.
Only whoever may know the number sees that event.
Choose the timeline in the form of the goal, or send its `ulid` as `timeline`. A goal over connections with one
database for each customer cannot: there is no number of everybody together.

## API

Everybody in the organization reads the goals of the models that they see. Editors of the model write
them.

```http
GET    /api/v1/goals                    without the values
POST   /api/v1/goals                    {"name":"Sales","dataset":"…","metric":"revenue","field":"paid_at","kind":"reach"}
GET    /api/v1/goals/{goal}             with the values
GET    /api/v1/goals/{goal}/now         {"unit":"month","block":{…},"parts":[…]}, a gauge as a card gives it and up to 200 parts, or null
PATCH  /api/v1/goals/{goal}
DELETE /api/v1/goals/{goal}             to the trash
PUT    /api/v1/goals/{goal}/values      {"values":[{"unit":"month","startsOn":"2026-12-01","value":100}]}
POST   /api/v1/goals/spreadsheet        file, unit and locale: what is in it, and nothing is saved
```

`"by": "branch"` in a goal gives numbers to each value of that field, and `"by": "@customer"` to each customer. A value
then has a `part`, as `{"part":"North","unit":"month","startsOn":"2026-12-01","value":40}`, which is the
ULID for a customer; without it, it is of everything together. Changing `by` erases the values of the parts. The spreadsheet has
them in the third column with `"parts": true`.

`startsOn` is the first day of the period. The periods that are not sent stay as they are, and a
`null` erases one. A request takes up to 400 values, a goal has up to 4,000, or 20,000 with parts, and an organization up to 300
goals.

In a widget of a model, `{"set": "<goal>", "label": "Goal"}` in `display.style.goals` is a line, and
`"goal": {"set": "<goal>", "unit": "month"}` beside `query` is what a gauge follows. Only an
analysis of a model takes them: one in SQL is refused when it is saved, and
so is a [question in steps](semantic-layer.md#questions-in-steps), whose last numbers are not the metric
of the model any more. The [tools of an agent](mcp.md) find
them, tell how one is doing and write them.

A [solution package](solution-packages.md) leaves the goals of the organization behind.
