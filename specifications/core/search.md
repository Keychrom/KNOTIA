# KNOTIA Core — Advanced Search

- Spec: `core/search`
- Version: 0.1 (v0.8.68)

`GET /api/v1/search` searches posts, accounts and tags with keyword terms,
structured operators, date ranges, protocol filters and sorting.

## 1. Query syntax (`q`)

- Whitespace-separated terms are combined with AND (all must match). Terms
  match case-insensitively against post content, content warning, author
  handle/display name/ID and tags.
- `"quoted phrase"` matches a phrase containing spaces. Double quotes toggle
  phrase mode; the quotes themselves are removed.
- `-word` excludes posts whose search text contains `word`. Negating an
  operator (`-has:...`) is rejected with `400 invalid_input`.
- Operators:
  - `from:<user>` or `from:@user@domain` — author filter. Without `@`, matches
    the local part of the author handle (e.g. `alice` matches `@alice@host`);
    with `@`, requires an exact handle.
  - `has:media|image|video|audio|poll|quote|cw` — attachment/poll/quote/CW
    filters. Attachment kinds use `media_type`, falling back to URL extension.
  - `is:reply|original|quote` — reply/original (not a reply)/quote filters.
  - `since:YYYY-MM-DD` / `until:YYYY-MM-DD` (or RFC 3339) — created-at range;
    date-only `until` is inclusive through 23:59:59.999999999 UTC.
  - `protocol:<name>` — protocol filter; validated against built-in protocols
    and registered adapters.
  - `sort:latest|oldest` — sort order.
- Unknown `key:value` tokens are treated as plain text terms.

## 2. Query parameters

- `q` (raw query), `protocol`, `scope=all|local`, `limit` (default 50, max
  200), plus structured equivalents `from`, `has`, `is`, `since`, `until`,
  `sort`. `has`/`is` accept comma-separated or repeated values and are ANDed
  with operators parsed from `q`. URL `from`/`since`/`until`/`protocol`/`sort`
  override parsed values.
- Validation errors return `400 invalid_input`: unknown has/is values, invalid
  dates, `since > until`, unknown protocol, invalid sort, empty `from:`,
  negated operators, unknown scope.

## 3. Response

```json
{
  "query": "needle from:bob has:poll",
  "text": "needle",
  "scope": "",
  "protocol": "",
  "sort": "latest",
  "posts": [ …PostView ],
  "count": 1,
  "post_total": 1,
  "accounts": [ …accountView ],
  "account_count": 1,
  "tags": [ { "name": "#knotia", "count": 2 } ],
  "parsed": {
    "text": "needle", "terms": ["needle"], "exclude": [],
    "from": "bob", "has": ["poll"], "is": [], "sort": "latest"
  }
}
```

- `post_total` is the number of matching posts after filters and
  block/mute filtering, before `limit`.
- `sort=latest` (default) orders newest first; `sort=oldest` oldest first
  (ties by post ID).
- Account search seeds from `from` when present, otherwise from the first
  positive term. With `from`, only matching accounts are returned; otherwise
  all terms and excludes must match username/handle/display name/bio.
- Blocked/muted accounts and keyword-muted posts are excluded as elsewhere.
- A blank query (no terms, excludes or operators) returns empty results.

## 4. Web UI

- Search view: search box with operator-aware placeholder, a 絞り込み button
  showing the active filter count, and an expandable filter panel with 投稿者,
  種類 (has), 投稿タイプ (is), プロトコル, 開始日, 終了日, 並び順 fields plus an
  operator hint. 条件をクリア resets filters and re-runs the current keyword.
- Results header shows 投稿 total / アカウント / タグ counts (and displayed post
  count when truncated) with result tabs すべて / 投稿 / アカウント / タグ.
  Tags render as clickable chips opening the tag timeline.
- 「この検索を保存」 serializes active filters as operators into the saved
  query string (max 200 characters); applying a saved search resets the filter
  form and searches the saved operator string.
