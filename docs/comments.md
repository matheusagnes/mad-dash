# Comments

People write to each other about a dashboard or a [document](documents.md): about all of it, about one
card, or about one text. A comment has answers, and whoever began it, or edits the dashboard, closes
the conversation when it is settled.

## Who reads them

- Whoever opens the dashboard reads its comments and may write.
- A conversation about a card is only for who may see the card. For the others it does not exist, and
  it does not count in the numbers that they see.
- When the card or the text leaves the dashboard, only the editors of the dashboard still read what
  was said about it, marked as such. When the card is erased from the trash, so are its comments.
- The author changes a comment. The author and the editors of the dashboard delete it, and with the
  first one go the answers.

Comments are apart from the dashboard. They are in no version, copy, file, PDF, [public
link](public-links.md), [embed](embedding.md) or subscription.

## The people of a customer

The people of a [customer](customers.md) read only the conversations that somebody shared with that
customer, and what they write themselves is shared from the start. Only an editor of the dashboard
shares a conversation, or takes it back, and the [audit trail](audit.md) has a line of it.

- They are not told who works for the organization: what the team writes is signed as the team.
- They do not mention people.
- When the dashboard goes to another customer, the new one does not read what was shared with the first.
- A dashboard that is of no customer has no comments for them, because the people of several customers
  may open it.

## Mentions

Type `@` to call somebody. The list has only people who can open the conversation, and a comment that
mentions somebody else is refused. Each one gets an email with the comment and its address. The server
looks again at what they may open right before it sends it. Editing a comment only tells who was not
in it before.

## API

- `GET /api/v1/dashboards/{ulid}/comments`: a page of the conversations, the newest first. It takes
  `about` (the ULID of a card or the id of a text, empty for the whole dashboard), `resolved`,
  `comment` (only the conversation that has it) and `draft`. `meta.open` counts the ones that go on.
- `POST /api/v1/dashboards/{ulid}/comments`: `text`, and maybe `about`, `replyTo`, `mentions` and
  `shared`.
- `PATCH` and `DELETE /api/v1/dashboards/{ulid}/comments/{comment}`: `text`, `mentions`, `resolved`,
  `shared`.
- `GET /api/v1/dashboards/{ulid}/comments/people`: who can be mentioned.

A text has up to 4,000 characters, a conversation up to 200 answers, and a comment up to 20 mentions.
An [agent](mcp.md) reads with `list_comments` and writes with `add_comment`, which the assistant of
the studio asks a person about first.
