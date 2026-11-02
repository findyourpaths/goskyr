# Scrape

Configuration-driven HTML extraction and existing next-link pagination.

## Key Types/Functions

- `Paginator` — next-link location, page cap and optional represented-calendar fields.
- `Page` — collects pages through the configured cache.

## Conventions

- Calendar period evidence is paired and contiguous; observe item activity before filtering and retain current-page records before stopping. Neither errors nor current-clock guesses establish an inactive frontier.
- A continuation fetch failure returns completed-page records plus its error after ordinary year processing, preserving page provenance without certifying calendar completion.

## Design Docs

- [Scraping design](../docs/design/design_scrape.md#pagination) — pagination contracts.
