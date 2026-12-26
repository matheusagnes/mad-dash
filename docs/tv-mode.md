# TV mode

For a screen on a wall. In the menu of a dashboard, **TV mode** asks which dashboards to show, how
long each tab stays and how often the numbers are read, and gives an address:

```text
/tv?d=01…,01…&turn=60&refresh=300&theme=dark
```

| Parameter | What it is | Limits |
| --- | --- | --- |
| `d` | the dashboards, in order | up to 50 |
| `turn` | seconds of each tab | 5 to 3600, 60 without it |
| `refresh` | seconds between two reads of the numbers | 30 to 86400, 300 without it |
| `theme` | `light` or `dark` | the one of the person without it |

Any other parameter is a filter, by its key, in every dashboard that has it
(see [dashboard filters](dashboard-filters.md)). Without one, the filters are the defaults of the
author, and not what the person left the last time.

A dashboard that is taller than the screen is shown in parts during its turn. The buttons at the
top pause, go back and go forward.

The page stays open for as long as the screen is on, without loading again. The last numbers of
each card stay in memory, one answer for each, so without a network the dashboards go on
turning with them; the reads are tried again until the network is back. A dashboard that was
published again changes at the next read. The screen is kept on where the browser lets a page do
that, which needs HTTPS.

The TV is signed in with an account, and shows what that account may see. Give it one of its own,
with the role of a reader. A session lasts at most `MD_SESSION_MAX_HOURS`, 30 days as it comes; then
the page asks to sign in.
