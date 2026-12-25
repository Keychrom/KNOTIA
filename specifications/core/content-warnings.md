# KNOTIA Core — Content Warnings (CW)

- Spec: `core/content-warnings`
- Version: 0.1 (v0.8.66)

Posts, replies and drafts may carry an optional `content_warning` (spoiler /
sensitive-content label). Clients hide the body, media, quoted card and poll
behind the warning until the viewer explicitly reveals it.

## 1. Model

- `model.Post.ContentWarning` (`content_warning` in JSON) and
  `model.Draft.ContentWarning`, `model.PostRevision.ContentWarning`.
- Value is trimmed; maximum 300 runes (`interop.MaxContentWarningRunes`).
  Longer values return `400 invalid_input`.
- Empty or whitespace-only warning means no warning.

## 2. API

- `POST /api/v1/posts`: accepts `content_warning`.
- `POST /api/v1/posts/{id}/reply`: accepts `content_warning`
  (router `ReplyWithWarning`; `Reply` remains as a wrapper without CW).
- `PATCH /api/v1/posts/{id}`: optional `content_warning`; `""` clears it.
  Changing the CW records the previous value in the post revision.
- Drafts (`POST/PUT /api/v1/drafts`) store and publish `content_warning`;
  scheduled drafts pass it to `CreatePost` when published.
- Responses (`PostView`, drafts, revisions, timeline, threads, search) include
  `content_warning` when set.
- Account export/import and mute-keyword filtering already cover
  `content_warning`.

## 3. Federation

- ActivityPub: outbound Note/Update `summary = ContentWarning`; inbound Note
  `summary` is stored as `ContentWarning` (Create and Update).
- KNOTIA (KNP): posts/updates carry `content_warning` in JSON and Update
  comparison includes it.
- Nostr: client-signed posts/replies add the NIP-36 `["content-warning", text]`
  tag when a CW is set (personal signing; bridge posts do not).
- Protocols without CW support (AT Protocol, Concrnt, Matrix, feeds) transmit
  the body without a warning.

## 4. Web UI

- Composer: 「CW」 toggle button and a single-line input (`maxlength=300`); the
  hint notes CW applies to KNOTIA and ActivityPub. Auto-saved local drafts
  include `cw_enabled` / `cw`.
- Reply box: 「コンテンツ警告 (CW) を付ける」 checkbox and input.
- Post card: CW shows a warning row with 「内容を表示」 / 「内容を隠す」. While
  hidden, content, attachments, quoted post and poll are not rendered. Reveal
  state is keyed by post ID (`post.id`), shared across timeline/thread/search.
- Quoted posts inside a quote card follow the same collapse independently
  (`quote:<post id>` key).
- Edit box accepts CW up to 300 characters; revisions show previous CW values;
  drafts list displays CW.
