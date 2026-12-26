# Quotes and weather

A card of a dashboard may show public numbers that change every day: **Add → Quotes and weather**.

- **Quotes and rates** of the Central Bank of Brazil: US dollar, euro and pound (selling), the Selic
  target, CDI, IPCA in the month and in 12 months, IGP-M. Each number has the date it is of, and the
  one before it.
- **Weather in a city** of Brazil, from MET Norway: now, and the lowest and highest temperature and
  the rain of today and the next two days.

The card always shows the source, its license and when it was asked. A number is of the date written
under it, and not of the moment the dashboard opens: the Central Bank publishes the exchange rate
once in each working day.

## Where it works

The studio, embeds, public links and the PDF. A message of a subscription does not have it. In the
layout it is a text item with `variant: "live"` and `live: {"quotes": ["usd"]}` or
`live: {"city": "3550308"}`, the number of the municipality at IBGE, so the MCP server and the
assistant write it too.

A visitor of an embed or a link receives the live cards of that dashboard, and cannot ask for others.
The same holds for the people of a [customer](customers.md) and for the
[pages in your system](host-login.md).

## How the server asks

- `api.bcb.gov.br`, at most once an hour for each quote, and `api.met.no`, at most once in three
  hours for each city. The answer is kept for every organization of the installation.
- When a source does not answer, the last numbers stay for up to 14 days, with their date, and the
  source is left alone for five minutes.
- No data of yours is sent. MET Norway requires the address of who calls: it receives
  `MD_STUDIO_URL`, and two decimals of the coordinates of the city.
- `MD_LIVE_DATA=false` turns it off, for an installation that may not reach the internet.

Stocks and agricultural prices are not here: their sources need a contract to show them to others.

## Licenses

| Source                                                                                       | License                   |
| -------------------------------------------------------------------------------------------- | ------------------------- |
| [Banco Central do Brasil](https://dadosabertos.bcb.gov.br/)                                  | ODbL                      |
| [MET Norway](https://api.met.no/doc/License)                                                 | CC BY 4.0 and NLOD 2.0    |
| [IBGE](https://servicodados.ibge.gov.br/api/docs/malhas?versao=3), the centers of the cities | free use, with the source |
