# Guided walkthrough recordings

The first-dashboard and customer-embed guides are available in Portuguese and
English. Their videos are actual recordings of the Studio and the downloaded
customer portal using fictional fixtures. They contain no audio; WebVTT tracks
provide descriptive Portuguese/English captions. Complete written steps accompany
each recording. The clips are intentionally paced demonstrations, not measured
user sessions or evidence for a five-minute/30-minute product claim.

- [First dashboard: Português](first-dashboard.pt-BR.md) / [English](first-dashboard.en.md).
- [Customer embed: Português](customer-embed.pt-BR.md) / [English](customer-embed.en.md).
- Media and captions: `docs/media/tutorials/`; `manifest.json` records duration,
  file size and source. Both clips together are approximately 2.24 MB.
- Source fixtures: `examples/sales-dashboard/sales.csv` and
  `examples/customer-portal/fixtures/customer-sales.csv`.

The sales clip uploads 36 rows, maps date/value/seller, includes only `paid`,
selects BRL and publishes a kit with 30 orders, 14,130 sales and 471 average order.
The integration clip starts with a published SQL analysis over its six-row fixture.
Its two customer values are checked at 200 and 100; cancelled/pending orders are
excluded. It then shows the actual downloaded React portal. This is one verified
fixture, not a claim that declaring a parameter proves arbitrary SQL isolation.

## Re-record locally

Requirements: the repository's frontend dependencies, Python 3, FFmpeg/ffprobe,
and a disposable local mad-dash instance with registration enabled and demo mode
**disabled**. The scripts accept only loopback API/Studio URLs and create a fresh
organization. Do not point recording tools at customer environments. Enable the
Studio and `http://127.0.0.1:4000` parent origins in the embed frontend configuration
before recording. See [embedding](embedding.md).

With your isolated API and Studio running, from the repository root:

```sh
TUTORIAL_API_URL=http://127.0.0.1:18741 TUTORIAL_STUDIO_URL=http://127.0.0.1:18742 node frontend/scripts/record-product-tutorials.mjs
```

Choose your actual loopback ports if different. The default output is
`/tmp/mad-dash-product-tutorials`; set `TUTORIAL_OUTPUT` consistently to use another
private directory. The script records the CSV flow and integration center, extracts
the downloaded portal and writes its server-only `.env` with mode 600. It never
prints credentials. The output directory contains a live temporary credential:
publish only the exported media, never the raw portal directory or environment file.

Install, test and build that extracted starter:

```sh
cd /tmp/mad-dash-product-tutorials/portal
npm ci
npm test
npm run build
npm run server
```

In another terminal in the same directory, run `npm run dev`. These processes use
ports 4001 and 4000; do not stop unrelated listeners to free them. After both are
ready, run from the repository root:

```sh
node frontend/scripts/record-portal-tutorial.mjs
python3 frontend/scripts/export-product-tutorials.py
```

The portal recording asserts customer values, absence of the other customer,
request-body spoofing, locked query parameters, reload and refusal to mint a new
token after logout. Export slows footage to 80% playback speed for reading, joins
the integration segments, generates synchronized captions and copies only MP4,
VTT and PNG media into `docs/media/tutorials` and `site/public/tutorials`.
Use `--input` on the Python exporter when recording into a custom directory.

The scripts do not deploy a site, contact prospects or record a real participant.
Stop the evaluation servers after review, revoke the evaluation credentials when
finished and discard their isolated database/storage according to your local
workflow. Keep real user-study recordings separate from this demonstration.

## Website entry and publication

The local site renders the same Markdown guide sources at
`/guides/first-dashboard/{en,pt-BR}` and `/guides/customer-embed/{en,pt-BR}`. Repository
links are mapped to the site's CSV/reference routes during rendering; language,
caption defaults and next actions follow the selected guide language.

`PUBLIC_STUDIO_DEMO_URL` is an optional **build-time** site setting. When unset,
the primary CTA honestly opens the browser-only sales example. When configured,
the home, header, software-house page and final CTA open the actual Studio demo.
Use the complete HTTPS `/demo` URL of a separately hosted temporary-demo instance;
HTTP loopback URLs are accepted only for local review. Credentials, query strings,
fragments, insecure non-local URLs and relative URLs are rejected at build time.
Changing this setting requires rebuilding the static site.

A local review can use the dedicated demo from [public-demo.md](public-demo.md):

```sh
cd site
PUBLIC_STUDIO_DEMO_URL=http://127.0.0.1:8088/demo npm run build
PUBLIC_STUDIO_DEMO_URL=http://127.0.0.1:8088/demo npm test
```

Set the same value when building and running the CTA test. This does not establish
public availability. The site remains intentionally excluded from Git; these
changes prepare local distribution assets without publishing or changing that rule.
