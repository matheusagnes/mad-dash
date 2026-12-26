# Templates for the customers

A template is a dashboard that becomes the one of each [customer](customers.md). It is made and changed
once. Each customer gets a copy that reads the connection of that customer, and follows the template until
somebody changes the copy.

## Make one

1. Make a dashboard over any connection with the tables that the customers have too.
2. Open it, and choose **Use as a template** in the menu of more actions.
3. In **Customers → Templates**, open it, choose the customers, and review what will happen.
4. Apply. Each copy is filed in a collection of its customer, with its own cards and models. With
   **Publish the copies**, the people of the customer see them at once.

The connection of a customer is chosen by itself when only one of its connections speaks the same SQL as the
one of the template. With more than one, or none, somebody has to choose. A copy only reads connections of its
customer, or the one of the template itself when it is of nobody.

A template that goes to other dashboards when somebody clicks brings them to the copy as well.

A dashboard cannot be a template while one of its cards [joins or asks other data](explore.md): the copy has no place
for it yet. The studio says so.

## Change it

What changes in the template does not reach the copies by itself. The page of the template says how many are
behind, and brings them up to date. For each customer it says one of these:

| | |
| --- | --- |
| Up to date | Nothing to do |
| Updated | The copy is again as the template |
| Stays as it is | Somebody changed or deleted something in the copy, and the review names what. It is never written over |
| Cannot be made | Why, like a connection that is missing |

Filing a copy in another collection, or giving it another theme, is not a change. The pictures and the theme of the
template go with the first copy. The copies use the same [maps of the organization](charts.md#maps-of-the-organization) as the template.

A copy that was deleted can be made again. The cards and models of the old one stay where they were. A dashboard that is no
longer a template leaves its copies as they are.

## One dashboard or many

[One database for each customer](customers.md#one-database-for-each-customer) does without copies: everybody sees
the same dashboard, with the rows of their own. Use it when all the customers should always see the same. Use a template
when some will ask for something of their own, or need a collection and a public link with their name on it.

## Who may

Editors who see all of the template may apply it to the customers that they work for, and administrators to any. They need to edit
the collection that the copy goes to. Somebody whose rows are limited by the
[data access rules](studio-row-security.md) may not, because the copy has the whole definition. Every copy that is made or
changed is in the [audit trail](audit.md).

## API and agents

| | |
| --- | --- |
| `GET /api/v1/templates` | The templates, with how many of your customers have each |
| `PUT /api/v1/templates/{dashboard}` | `{template: true}` makes a template of a dashboard |
| `GET /api/v1/templates/{dashboard}` | Its sources, and for each customer the copy, the connections that may answer and the one suggested |
| `POST /api/v1/templates/{dashboard}/plan` | What applying would do. It writes nothing |
| `POST /api/v1/templates/{dashboard}/copies` | Makes the copies: `{customers: [{customerUlid, sources?, collectionUlid?}], publish?}`, up to 100 at once |

`sources` maps the `key` of a source to the ULID of a connection, and what it leaves out gets the suggested one. The answer has a
`status` for each customer: `created`, `updated`, `unchanged`, `kept` or `refused`, with a `reason`. One that is refused does not
stop the others.

Agents have `list_templates`, `get_template` and `apply_template`, which takes `dryRun` and asks a person first in the chat of
the studio.

## Ready-made dashboards

Under the templates are the dashboards that come with the product, one for each service that a
[connected account](connected-accounts.md) may be of: ads, social networks, sites and searches. An account that already
has rows gets its dashboard with one click, filed in the place of the customer that the connection is of. The cards are
made of the tables that the account reads, so one that reads less has fewer cards.

It is a dashboard like any other: change it, or make it a template for the other customers.
