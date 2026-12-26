# Referrals

For an installation that sells to many organizations. `MD_REFERRALS=true` gives each one a link to share,
and writes down which organizations signed up with it.

**It only counts.** Nobody is paid, and no price changes: that is for whoever runs the installation to
decide and to do, with the list below.

## The link

An administrator turns it on in **Settings › Referrals**. It leads to `/register?ref=…`. The browser
remembers the code until the tab is closed, so it also counts for somebody who looks around first, or who
signs up with Google, Microsoft or GitHub (`MD_SOCIAL_SIGN_UP`).

- An organization has one referral at most, from the moment it is made, and it does not change.
- Whoever was invited to an organization that exists does not count.
- A code of nobody is ignored, and the person signs up as usual.
- The page shows the day of each sign-up and whether the organization still exists, without its name.

## The list

```bash
mad-dash:referrals --from=2026-12-01 --to=2026-12-31 > referrals.csv
```

It has the day (UTC), both organizations and whether the new one still exists. Nothing tells apart
somebody who invites themself with another address, so look at the list before paying.

Over the API: `GET /api/v1/referrals` and `POST /api/v1/referrals`, for administrators.
