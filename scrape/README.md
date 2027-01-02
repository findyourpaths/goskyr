# Scrape

Configuration-driven HTML extraction and existing next-link pagination.

## Key Types/Functions

- `Paginator` — next-link location, page cap, optional represented-calendar fields and an optional `query_param` that advances one page-number parameter of the current URL while the location matches, for pagers with page numbers or no links.
- `Page` — collects pages through the configured cache.
- `PageWithReads` also reports each page's list-selector match count before filtering, with a missing count for a failed read.

## Conventions

- Calendar period evidence is paired and contiguous; observe item activity before filtering and retain current-page records before stopping. Neither errors nor current-clock guesses establish an inactive frontier.
- A continuation fetch failure returns completed-page records plus its error after ordinary year processing, preserving page provenance without certifying calendar completion.

## Design Docs

- [Scraping design](../docs/design/design_scrape.md#pagination) — pagination contracts.
