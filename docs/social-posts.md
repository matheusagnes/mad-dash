# Social posts

**Posts** in the studio has the calendar of what goes out in Instagram, Facebook, Threads, TikTok,
LinkedIn, YouTube, Pinterest and Google Business Profile. People write there, look at how the post will
be in each network, ask for a review, and confirm it. It is off until an administrator connects an
account and turns on a page.

It is all tested against servers that imitate each network, with the answers of its own documentation.
None of it was tried with a real account by the project.

## Who publishes

- **A person confirms each post**, signed in to the studio: an editor or an administrator who works for
  the customer of the post. Nothing else publishes. An API key, a program that came through
  [MCP](mcp.md) and the assistant write drafts, change them, comment and ask for a review; confirming is
  refused to them with `post.needs_person` or `auth.forbidden`, whatever the role is.
- **Scheduling is confirming ahead.** The confirmation is of exactly those words, files, options, page
  and time. When one of them changes, also through a [variable](#words-that-repeat), the post waits for a
  person again. The title is only for the calendar and changes nothing.
- An approval is about the content, and publishes nothing. It ends when the content changes.
- Before it goes out, everything is looked at once more: whether who confirmed still may, whether the
  page is on, whether the customer is not archived, and the limit of the day.

The pages where posts go out are connected apart from the [accounts that are read](connected-accounts.md),
with another app and another permission. A page that was added begins **off**, and takes at most ten
posts in a day until an administrator chooses another number. The network may have a smaller limit of
its own.

## Ask a customer to approve

**Posts → Approval links** makes an address for some posts of one customer, or some of the organization.
Whoever has it opens `/p/posts/…` without an account, sees each post with its pictures, words, pages and
time, and approves it, asks for a change or comments. It works on a phone, in the language of the
organization and with its brand or the one of the customer.

- **An answer never publishes, schedules or cancels.** It is a note in the post, with the name that the
  person typed and the mark *through the link*. Who made the link is told by email, with the answers of a
  few minutes together.
- **A change that is asked for keeps the post in.** When it comes after a person confirmed the post, the
  post does not go out at its time, and who confirmed it is told at once. They change the post, or confirm
  it again as it is. If nobody does, it fails with *asked to change*. The same happens when somebody of
  the team asks, and an approval that comes later does not let the post go: only a person who confirms it
  does. What the network already has cannot be kept in.
- An approval is of the content that was on the screen. If it changed meanwhile the page shows it again,
  and a change after the approval ends it.
- The page does not have the title of the post, what the team says to each other, who confirmed it, nor
  what is wrong with it. A comment has a box to show it to who has the link. The answers of one link are
  not in another.
- A link has a last day, which begins as thirty days from now, and may have a password. Ending it is at
  once and for good. Pictures and videos open with signed addresses that last one hour, also after that.
- A link has posts of one customer only. When one of them becomes of another customer, or the customer is
  archived, it opens nothing, whoever made it is told once, and it stays closed until a person chooses
  its posts again.
- Search engines are told not to keep the page, and requests are limited for each network: 60 readings
  and 30 answers in a minute, and the same limits of passwords as a [public link](public-links.md).

Editors and administrators who work for the customer make links, signed in to the studio. API keys, MCP
and the assistant do not. The demonstration opens none.

## What became of a post

Each page of a post has its own state, so one that failed does not touch the others.

| State | What it is |
|---|---|
| draft, in review, approved | nobody confirmed it. It does not go out |
| scheduled | a person confirmed it, and it goes out at its time |
| on hold | it is scheduled, and somebody asked for a change after that. It waits for a person to confirm it again |
| publishing | the network is taking it |
| published | it is out, with its address |
| failed | it is not out, and the studio says why. A person may confirm it again |
| unknown | it was sent, and the answer was lost |

**Nothing is sent twice.** mad-dash writes down that it is publishing before it calls the network. When
the answer is lost, or the server ends in the middle, it does not send again: it asks the network
whether the post is there, for about an hour and a half. If the network does not say, who confirmed is
told by email, looks at the page, and says in the studio whether it is out. Only a post that is known not
to be there can be confirmed again.

What each network can say is not the same. Instagram, Threads, TikTok and YouTube answer about the very
post that was sent. In the feed of Facebook, in LinkedIn, Pinterest and Google Business Profile, the post
is looked for by its words among the last ones of the page, which proves that it is there and never that
it is not.

**A post that is late does not go out by itself.** When the server was out for longer than
`MD_POSTS_LATE_MINUTES` after its time, the post fails with *late*, and a person decides.

## Connect a network

An administrator, in **Posts → Accounts**:

1. **Register an app** at the network, once. The studio shows the return address to paste, which is
   `/posts/callback`. The person who installs mad-dash can do it for every organization with
   [settings](configuration.md#social-posts).
2. **Connect** the account of somebody who administers the page.
3. **Add the page**, say of which customer it is, and turn it on.

Most networks only let an app publish for everybody after they look at it:

| Network | Until it is approved |
|---|---|
| Instagram, Facebook, Threads | only the people with a role in the app can connect |
| TikTok | posts are only seen by who made them. Its app also needs the domain of mad-dash verified, for photos |
| LinkedIn | the Community Management API has to be asked for |
| YouTube | videos stay private |
| Pinterest | with trial access, only who made a pin sees it |
| Google Business Profile | the API has to be asked for |

Instagram, Threads, the photos of TikTok, and Facebook bring the pictures and videos from mad-dash. For
that the address of the installation (`APP_URL`) has to be on the internet, with `https`. The address of
each file is signed, only opens that file, and ends after a day.

## What a post takes

The editor counts letters and looks at the files for each network as the person writes, and what is wrong
has to be mended before it can be confirmed. Only the limits that a network writes in its documentation
are checked. The others are left to its answer: how long a text may be in Facebook, LinkedIn and Google
Business Profile, how large a picture may be in Pinterest and TikTok, and the size of the videos of
Facebook and Pinterest.

Pictures and videos come from the computer, from Google Drive or from Canva, where each person signs in
and sees only their own files. A copy is kept here, so changing the file there does not change a post.
Pictures become JPEG, without the place and the camera that they had. Videos keep their sound, pictures
and subtitles as they came, and lose the place, the camera and the other tracks that a phone or a drone
writes. A file that is in no post is deleted after sixty days, and the ones of a customer that is deleted
leave the disk in the next night.

### Words that repeat

- **Variables**: `{{phone}}` in a text becomes the value of the customer of the post, or the one of the
  organization.
- **Hashtags** and **signatures** are put in the text with a click, for each customer.

The assistant suggests captions from what somebody asks. They are only text: the person takes one,
changes it, or leaves it.

## API

| | |
|---|---|
| `GET /api/v1/posts` | the posts of a period (`from`, `to`), or the newest. Also `status`, `network`, `customerUlid`, `search`, `undated` |
| `POST /api/v1/posts` | writes a draft |
| `GET`, `PATCH`, `DELETE /api/v1/posts/{post}` | reads, changes or deletes one |
| `POST /api/v1/posts/{post}/notes` | comments, asks for a review, approves or asks for a change |
| `POST /api/v1/posts/{post}/cancel` | takes the confirmation back |
| `POST /api/v1/posts/{post}/confirm` | only for a person |
| `GET`, `POST /api/v1/posts/links` | the approval links, only for a person: `name`, `posts`, `lastDay`, `password` |
| `PATCH`, `DELETE /api/v1/posts/links/{link}` | changes or ends one |
| `GET /api/v1/posts/networks` | what each network takes |
| `GET /api/v1/posts/profiles` | the pages |
| `GET`, `POST /api/v1/posts/files` | the pictures and videos |

[Webhooks](webhooks.md) tell when one is written, approved, published or fails, without its words.
