/** What `mad-dash init` writes for the agents that work in the repository. */
export const AGENTS = `# Content of mad-dash

These files are the dashboards, cards and models of a mad-dash organization.

- One file for each thing, named by its slug: \`collections/\`, \`themes/\`, \`models/\`, \`snippets/\`,
  \`glossary/\`, \`timelines/\`, \`cards/\`, \`dashboards/\`.
- Files name each other by slug: a dashboard has the slugs of its cards, and a card the slug of its
  model. The slug inside of the file is what counts, and another slug is another thing.
- Keep the order and the names that are there. Copy the shape of a file that exists before you write
  a new one.
- Never write a password, a token or the address of a database here. \`source\` is only the name of a
  connection that exists in mad-dash.

Before you finish:

\`\`\`bash
npx @mad-dash/cli plan .      # what would change, and what is wrong. It writes nothing
\`\`\`

A person applies it with \`npx @mad-dash/cli import .\`, or by merging the branch.
`;

export const WORKFLOW = `# Shows what a pull request would change, and applies it when it is merged.
name: mad-dash
on:
  pull_request:
  push:
    branches: [main]
permissions:
  contents: read
jobs:
  content:
    runs-on: ubuntu-latest
    env:
      MAD_DASH_URL: \${{ vars.MAD_DASH_URL }}
      MAD_DASH_API_KEY: \${{ secrets.MAD_DASH_API_KEY }}
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-node@v4
        with:
          node-version: 22
      - if: github.event_name == 'pull_request'
        run: npx @mad-dash/cli plan .
      - if: github.event_name == 'push'
        run: npx @mad-dash/cli import . --publish --yes
`;
