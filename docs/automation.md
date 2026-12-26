# Zapier, Make and n8n

Three connectors, in [`packages/`](../packages), put mad-dash in the automations of a company:
send the report of the month to a folder, open a task when an alert goes off, tell a system that a
dashboard was published. They only use the [public API](api.md) and its [webhooks](webhooks.md).

**None of them is published yet.** Each one is installed from the repository, in your own account.

| | Zapier | Make | n8n |
|---|---|---|---|
| Folder | `packages/zapier` | `packages/make` | `packages/n8n-nodes-mad-dash` |
| Something happens (any event of a [webhook](webhooks.md#events)) | yes | yes | yes |
| Make a PDF of a dashboard, or a file of an analysis | yes | yes | yes |
| Read the numbers of an analysis | yes | yes | yes |
| Checks the signature of what arrives | yes | no | yes |

## The key

An administrator makes an [API key](api-keys.md) for it, and gives it only what it needs:

- to start when something happens, the role of administrator, `webhooks:write`, and the scope of
  [each event](webhooks.md#what-a-key-may-hear);
- to make files, `files:read`, and `dashboards:read` and `widgets:read` for the lists to choose from.
  Here the smallest role is enough, and the files have only the rows that the key may see;
- to read the numbers of an analysis, `widgets:read` with the smallest role. They are the ones that the key may see;
- in every case `organization:read`, which is how the connection is tested.

Make one key for each service. When it is revoked, the webhooks that it made end too.

## Zapier

```bash
cd packages/zapier
npm install && npx zapier-platform-cli login
npx zapier-platform-cli register "mad-dash" && npx zapier-platform-cli push
```

It is then in your account, for you and who you invite. **Make a File** waits up to 20 seconds. A
file that takes longer goes on being made, and Zapier tries again in the step that uses it.

## Make

Make has no upload for an app: in **Custom apps**, create one with the name `mad-dash` and paste
each part in its place.

| In Make | From `packages/make` |
|---|---|
| Base | `base.json` |
| Connection, of the type *Basic* | `connection/`: `communication.json` and `parameters.json` |
| Webhook, of the type *Dedicated*, attached, with the connection | `webhook/`: `communication.json`, `attach.json`, `detach.json` and `parameters.json` |
| RPCs `listDashboards` and `listAnalyses`, with the connection | `rpcs/list-dashboards.json` and `rpcs/list-analyses.json` |
| Module *Watch events*, instant trigger, with the webhook | `modules/watch-events/` |
| Module *Make a PDF of a dashboard*, action | `modules/make-dashboard-file/` |
| Module *Make a file of an analysis*, action | `modules/make-analysis-file/` |
| Module *Download a file*, action | `modules/download-file/` |
| Module *Read the numbers of an analysis*, action | `modules/read-analysis/` |

In each module `parameters.json` is its mappable parameters. A file is made in the queue, so make
it in one scenario, and download it in another that begins with the event *A file is ready*.

Make does not give an app the bytes that arrived, so this one does not check the signature: the
address of the webhook, which only Make and mad-dash know, is what protects it. Do not decide
anything important with a message alone.

## n8n

For an n8n of your own:

```bash
cd ~/.n8n && mkdir -p nodes && cd nodes
npm install /path/to/mad-dash/packages/n8n-nodes-mad-dash
```

Start n8n again. It has **mad-dash Trigger** and **mad-dash**, which waits for the file for as long
as you choose. When mad-dash turns off a webhook that failed too much, activating the workflow
again makes another.

## Pluga and others without a connector

Pluga does not publish how somebody from outside makes a connector. As any other system that receives a
webhook, it works without one:

1. In the other system, start an automation with a webhook, and copy the address that it gives.
2. In **Settings › Webhooks**, create one with this address and the [events](webhooks.md#events).
3. Use **Test**, and choose the fields in the other system: `event`, `subject.name`, `subject.url`.
4. To bring a file or a number, add a step that asks an address, with the header
   `Authorization: Bearer <the key>` and a route of the [API](api.md), such as
   `GET /api/v1/widgets/{ulid}/render`.

When the other system can run code, [check the signature](webhooks.md#the-message).
