# Changes of ads

**Ads** in the studio pauses a campaign or an ad, turns it on again, and puts another creative in an ad,
in Meta Ads. It also [boosts a post](#boost-a-post). A person confirms each change. It is off until an
administrator connects a login that may change ads, adds an ad account and turns it on.

It is all tested against a server that imitates the network, with the answers of its documentation. None
of it was tried with a real account by the project. Begin with an account and a campaign that matter little,
and read [what the documentation of Meta does not say](#what-the-documentation-of-meta-does-not-say).

## Who changes them

- **A person confirms each change**, signed in to the studio: an editor or an administrator who works for
  the customer of the account. Nothing else changes an ad. An API key, a program that came through
  [MCP](mcp.md) and the assistant can propose a change, and confirming is refused to them with
  `ad.needs_person` or `auth.forbidden`, whatever the role is.
- **An alert and the [health of an account](connected-accounts.md#the-health-of-an-ad-account) only open the
  page.** An alert about a card with the numbers of an account that can be changed has a button for it,
  in emails and in Slack.
- **The confirmation is of what is on the screen**: the account, the campaign, what changes, how it is now,
  and how it will be. When somebody confirms, the network is asked again how things are. If something is
  not as it was on the screen, nothing is changed, and the person looks at it again.

## What it may spend

Turning something on spends money, so an administrator says **the most that each account may spend in a
month**. Without it nothing can be turned on from here. Pausing and changing a creative do not need it.

The screen shows the budget of each day, what the account spent in this month as the network says at that
moment, and the most that the campaign may spend until the end of the month: its budget of a day for
each day that is left, today included, or what is left of a budget for all of its time. It is only turned on
when all of this fits in the limit:

> spent in the month + what was turned on from here in the month and may still spend + this one

- The month is the one of the time zone of the ad account.
- What was turned on from here counts until it is paused from here, so the sum may be larger than what will be
  spent, and is never smaller because of it.
- **The limit does not stop a campaign that is running**, and campaigns that were turned on elsewhere count
  only for what they already spent. For a limit that stops the ads, use the one of the network itself.
- The network may spend more than the budget of a day on a day, and makes up for it on others.
- When the network does not say the budget, the campaign cannot be turned on from here.

## Boost a post

A post that went out from [here](social-posts.md) to Facebook or Instagram has **Boost the post** beside its link. Somebody
chooses the ad account, the amount for all of the days, from 1 to 30 days, the countries and the ages, and sees all of it
again before they confirm. The post and the ad account have to be of the same customer. Stories cannot be boosted.

- mad-dash makes a campaign for the post, **paused**, with that amount as its whole budget, and only then turns it on. The
  limit of the month is checked right before it is turned on. All of the amount counts in the limit from the confirmation
  until the days end, although part of it may only be spent in the next month.
- **It is not paid twice.** Making the campaign spends nothing, so when an answer is lost there, it was not made, and a
  paused campaign with the name `mad-dash · page · id` may be left at the network. When the answer of turning it on is
  lost, the network is asked, as below. Whoever confirms again after a failure has the first campaign put in the archive
  before another is made, and cannot when the first one is running.
- To stop a boost, pause its campaign like any other.
- **Posts about credit, jobs, housing, elections or politics** have rules of their own at Meta, and are not declared here:
  boost them there.
- For countries of the European Union, Meta asks who pays for the ad and who benefits. Fill in both in the
  ad account there: mad-dash does not send them, and without them Meta may refuse the campaign.

### What the documentation of Meta does not say

These are what mad-dash sends or counts on, and the pages of Meta that we read do not confirm. A real account has to:

- that a campaign for the engagement of a post is charged by impressions (`billing_event`);
- that the creative may go inside of the request that makes the ad, and not in one before it;
- that `advantage_audience: 0` is needed to keep to the countries and ages that somebody chose;
- that `ads_management`, `pages_show_list`, `pages_read_engagement` and `instagram_basic` are all of the permissions;
- that the id that Facebook gave to a reel is the one that promotes it;
- how many decimals the money has in every currency: the pages only show some of them;
- that a paused campaign never spends. They say what paused is, and do not promise it in these words.

When Meta refuses one of the first ones, the campaign is not made or stays paused, and the studio says so.

## What became of a change

| State | What it is |
|---|---|
| proposed | nobody confirmed it. Nothing changed |
| confirmed, being sent | on its way |
| done | the network made it |
| not made | nothing changed, and the studio says why. A person may confirm it again |
| nobody knows | it was sent, and the answer was lost |

**Nothing is sent twice.** mad-dash writes down that it is sending before it calls the network. When the
answer is lost, or the server ends in the middle, it only asks the network how the campaign or the ad is, for
about twenty minutes. If it is as somebody wanted, it is done. If it is as before, it was not made. If the network
does not say, who confirmed is told by email, looks there, and says in the studio how it is. Until then nothing else is
changed in the same campaign or ad.

A change that waits for more than `MD_POSTS_LATE_MINUTES`, because a server was out, is not made: a person
decides again. Everything about it is in the [audit trail](audit.md).

## Connect an account

An administrator, in **Ads → Accounts**:

1. **Register an app** at Meta with the permission `ads_management`, once, and for boosting posts also
   `pages_show_list`, `pages_read_engagement` and `instagram_basic`, which only read. It is another app: the one that reads
   the [connected accounts](connected-accounts.md) never has a permission to change anything. The return
   address is `/posts/callback`, the same of the [posts](social-posts.md). The person who installs mad-dash can do it for
   every organization with [settings](configuration.md#changes-of-ads).
2. **Connect** the account of somebody who may manage the ads.
3. **Add the ad account**, say of which customer it is and how much it may spend in a month, and turn it on.

Until Meta looks at the app, only the people with a role in it can connect.

## API

| | |
|---|---|
| `GET /api/v1/campaigns/changes` | the changes, the newest first. `status`, `account` |
| `POST /api/v1/campaigns/changes` | proposes one: `accountUlid`, `kind` (`pause`, `resume`, `creative`), `level` (`campaign`, `ad`), `id`, `creativeId`, `why` |
| `POST /api/v1/campaigns/boosts` | proposes to boost a post: `accountUlid`, `place` (of the post), `amount`, `days`, `countries`, `ageMin`, `ageMax`, `why` |
| `GET`, `DELETE /api/v1/campaigns/changes/{change}` | reads one, or discards it while nobody confirmed it |
| `POST /api/v1/campaigns/changes/{change}/refresh` | looks at the network again |
| `POST /api/v1/campaigns/changes/{change}/confirm` | only for a person |
| `GET /api/v1/campaigns/accounts` | the ad accounts |
| `GET /api/v1/campaigns/accounts/{account}/campaigns` | the campaigns, or the ads of one with `campaign` |
| `GET /api/v1/campaigns/accounts/{account}/creatives` | the creatives |
