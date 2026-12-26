# What runs Python for the transforms

`mad-runner` takes the code that somebody wrote and the rows that it reads, and gives back the table that
the code makes. The server asks it, and an installation without it has everything else.

```bash
docker build -t mad-runner:latest runner
docker run -d --name mad-runner --restart unless-stopped \
  --network none --ipc none --read-only \
  --cap-drop ALL --cap-add SETUID --cap-add SETGID --cap-add KILL --cap-add CHOWN \
  --security-opt no-new-privileges --memory 3g --memory-swap 3g --cpus 2 --pids-limit 64 \
  --sysctl kernel.shmall=0 --sysctl kernel.msgmni=0 \
  -v mad-runner:/run/mad-runner mad-runner
```

Each of these is part of the lock, so leave none out. The server has the volume too, and asks on
`/run/mad-runner/runner.sock` as a member of the group `10001`, which is the one of its image. `--memory` has
to be more than `-slots` × `-memory`, which are 2 and 1024 megabytes.

## The code

```python
types = {"day": "DATE"}  # only for a column that would be of another type

def transform(orders, customers):
    joined = orders.merge(customers, on="customer_id")
    return joined.groupby(["day", "region"], as_index=False).agg(total=("total", "sum"))
```

The parameters of `transform` are the names of the tables that it reads, and it gives a `DataFrame`. `pandas` (`pd`)
and `numpy` (`np`) are there, with the standard library, and nothing else can be installed.

What comes in as `DECIMAL` is a `decimal.Decimal`, so sums of money are exact. A date and a time come as
`datetime64`. A column that goes out is of one kind: whole numbers, numbers, exact numbers, texts, dates, times
or true and false. A missing value is empty, and so are `NaN` and infinity. Two columns cannot have the same name, not even
with other capitals.

## Asking

`POST /run`, with one JSON in each line. The first one says what to do, and then come the rows of each table, in the
same order, with `null` after each one:

```
{"code": "…", "seconds": 60, "rows": 1000000, "inputs": [{"name": "orders", "columns": [{"name": "id", "type": "BIGINT"}]}]}
{"id": 1}
{"id": 2}
null
```

`rows` is how many the code may make. The answer is in lines too: `{"columns": […]}`, a `{"row": {…}}` for each row,
and at the end `{"done": {"rows", "ms", "said"}}` or `{"failure": {"code", "message", "line", "said"}}`. `said` is what
the code printed, up to 64 KB: it may be a row, so it is only for who may read them, and not for a log. **An answer without that last line is not whole**, and one with a failure is
worth nothing, whatever came before.

The types and the values are the ones of a [delivery of the lake](../lake/README.md#a-delivery): an exact number, a
date and a time are texts.

| Code | What happened |
| --- | --- |
| `code` | The code has an error. `line` is where |
| `shape` | What it gave is not a table, or a column has values of more than one kind |
| `memory` | It needed more memory than it may use |
| `timeout` | It took too long |
| `too_large` | It made more rows, or more megabytes, than it may |
| `stopped` | It ended without a table, or whoever asked went away |

The message of an error may have a value of the rows, so it is only for who may read them.

`503` with `{"code": "busy"}` is for when every place is in use for `-wait`. `GET /healthy` says how many there are.

Whoever closes the connection ends the run at once.

## What keeps a code in

It has the rows that it was given, and has to give a table back. Nothing else should be possible, so the tests
in `box/box_test.go` try to do it from inside.

1. **No network.** The container has none, and the server talks to it through a file.
2. **A process and a user for each run.** The number of the user is not used again for a million runs. It is not the
   one of the launcher, of the server nor of another run, so it cannot read, stop or trace them, nor open the
   socket.
3. **Limits that it cannot raise**, set before the code is read: memory, no other process or thread, no file written,
   not even in memory. The launcher ends it when its time is over.
4. **Nothing to find.** The disk is read-only and has only Python. No variable, no key and no address is given to
   it, and nothing stays from one run to the next.
5. **What it answers is not trusted.** The launcher reads each line, and only passes on columns of the types above,
   and rows.

What is left is the kernel, which is the one of the machine: a hole in it could be a way out, as in any container.
Whoever lets strangers write code should give `mad-runner` a machine of its own.

The launcher starts as root in the container, with only what it takes to choose the user of each run, to end it and to
give the socket to the server.
