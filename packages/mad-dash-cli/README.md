# `@mad-dash/cli`

The command line of mad-dash, over its [public API](../../docs/api.md). It has no dependency.

It is not on npm yet. Until then, install it from the repository:

```bash
git clone https://github.com/matheusagnes/mad-dash
cd mad-dash/packages/mad-dash-cli && npm ci && npm run build && npm install -g .
```

```bash
mad-dash login                    # asks for the address and for an API key
mad-dash export content           # dashboards, cards, models and the rest, as YAML files
mad-dash plan content             # what the files would change. It writes nothing
mad-dash import content --publish
mad-dash report dashboard 01J… --param region=north --out sales.pdf
mad-dash api GET /dashboards
```

`mad-dash --help` has all of them, and [Content as code](../../docs/content-as-code.md) the files.

In a pipeline, set `MAD_DASH_URL` and `MAD_DASH_API_KEY` in place of `login`. The key needs the
role of administrator and the limit `code` for the files, `dashboards` or `widgets` for reports.
`mad-dash init` writes an example for GitHub Actions and a guide for the agents that work in the
repository. Both call `npx @mad-dash/cli`, which works once the package is on npm: until then,
change it for the path of your build.

- `login` keeps the key in `~/.config/mad-dash/config.json`, which only you can read. It is never an
  argument, because other programs can see the arguments of a command.
- `import` shows the plan and asks. With `--yes` it does not ask. Nothing goes to the trash without
  `--prune`.
- `export` only writes in the folders of the content, and leaves the other files alone.
- The server counts how many requests came from each command, by key: **Settings > API keys**.

## From a checkout

```bash
cd packages/mad-dash-cli
npm ci && npm test && npm run build
MAD_DASH_TEST_URL=http://localhost:8000 npm test     # also with a server that has `db:seed demo`
node dist/cli.js --help
```
