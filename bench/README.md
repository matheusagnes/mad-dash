# Backend benchmark

Measures a production image from the outside, through the public API only, so the
PHP backend and its [Go rewrite](../docs/plans/2026-12-25-laravel-go.md) are measured
by the same script.

```sh
docker build -t mad-dash-bench:php .
bench/run.sh mad-dash-bench:php result.json     # one to two minutes
```

It needs Docker and Node 22, and removes the containers it creates. The web role gets
four CPUs. The customer database is PostgreSQL with one table of a million rows and
one of a thousand.

| Key | Meaning |
|---|---|
| `startupMs` | from starting the container to a healthy answer |
| `memory` | web, worker and scheduler, idle and after the load |
| `requestMs` | two small endpoints, one request at a time |
| `openMs` | opening a dashboard with 12 widgets, six requests at a time like a browser. `smallTable` and `largeTable` skip the result cache |
| `customerConnectionsPerOpen` | sessions opened on the customer's database by one dashboard |
| `load` | 20 people opening dashboards at the same time, without cache |

Timings depend on the machine and on what else it is doing. To compare two images,
run them one after the other on the same idle machine, and repeat until two runs
agree. Results are kept in `docs/verification/`.
