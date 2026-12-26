# The assistant in Slack

People ask the [assistant](assistant.md) from Slack, in a direct message or, if an administrator wants,
in a channel. **It only reads**: nothing is created, changed, shared or deleted from there.

## Connect it

An administrator, in **Settings › Assistant**:

1. copies the manifest, and makes an app with it at [api.slack.com/apps](https://api.slack.com/apps). The
   installation needs an address (`APP_URL`) that Slack reaches with https;
2. installs the app in the workspace;
3. pastes its *Bot User OAuth Token* and its *Signing Secret*.

The app asks for `chat:write`, `im:history` and `app_mentions:read`: it reads what is written to it, and
no other message. The token and the secret are stored encrypted, and are never shown again.

## Who asks

Slack does not say who somebody is in the studio, so nobody is recognized by their email. Each person gets
a code in **Settings › Account and sign-in** and sends it to the app in a direct message. It works once, for
ten minutes. Whoever has the code of somebody else asks as them, so it is not for passing on.

- Each one asks with their own role, access and [row rules](studio-row-security.md). It takes an `editor`,
  as in the studio.
- Somebody who left, was turned off, or is out of the hours of the organization has no answer. The same
  goes for who misses the second factor that the organization requires.
- An organization that [only opens from its own networks](accounts.md) does not answer in Slack: nobody
  knows where a message was written.

## Where it answers

In a thread, which is one conversation for each person. In a channel **everybody reads the answer**, which
has what the person who asked may see, and says so. That is why it starts turned off. It never answers in a
channel shared with other companies.

The questions go to the AI account of the person, or to the one of the organization, and count in its
limits. Administrators do not read these conversations in the studio. Slack keeps the messages by its own
rules.

| Method | Endpoint | Who |
|---|---|---|
| GET, PUT, DELETE | `/api/v1/ai/slack` | an administrator |
| GET, DELETE | `/api/v1/ai/slack/me` | the person |
| POST | `/api/v1/ai/slack/me/code` | the person |

`SLACK_URL` changes the address of the API of Slack.
