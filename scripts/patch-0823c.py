import io
for p, old, new in [
 ('server/release/release.go','const CurrentVersion = "0.8.22"','const CurrentVersion = "0.8.23"'),
 ('web/package.json','"version": "0.8.22"','"version": "0.8.23"'),
 ('web/package-lock.json','"version": "0.8.22"','"version": "0.8.23"'),
]:
    s=io.open(p,encoding='utf-8').read()
    assert old in s, p
    s=s.replace(old,new)
    io.open(p,'w',encoding='utf-8',newline='\n').write(s)

p='.env.example'
s=io.open(p,encoding='utf-8').read()
old='''# KNOTIA_ATPROTO_BRIDGE_IDENTIFIER=bridge.bsky.social
# KNOTIA_ATPROTO_BRIDGE_APP_PASSWORD='''
assert old in s
s=s.replace(old,'''# KNOTIA_ATPROTO_BRIDGE_IDENTIFIER=bridge.bsky.social
# KNOTIA_ATPROTO_BRIDGE_APP_PASSWORD=
# Optional: explicit PDS base URL when it is not discoverable from the DID
# document (e.g. a Blacksky or self-hosted AT Protocol PDS).
# KNOTIA_ATPROTO_BRIDGE_PDS=''',1)
io.open(p,'w',encoding='utf-8',newline='\n').write(s)

p='specifications/core/settings.md'
s=io.open(p,encoding='utf-8').read()
s=s.replace('`atproto_bridge_identifier`, `atproto_bridge_app_password`, `concrnt_servers`','`atproto_bridge_identifier`, `atproto_bridge_app_password`, `atproto_bridge_pds`, `concrnt_servers`')
s=s.replace('`atproto_bridge_identifier` / `atproto_bridge_app_password`\n  reconfigure the instance AT Protocol bridge and retry its PDS login.','`atproto_bridge_identifier` / `atproto_bridge_app_password` /\n  `atproto_bridge_pds` reconfigure the instance AT Protocol bridge and retry\n  its PDS login.')
io.open(p,'w',encoding='utf-8',newline='\n').write(s)

p='specifications/interoperability/atproto.md'
s=io.open(p,encoding='utf-8').read()
old='''- **Instance bridge (v0.8.22):** operators can configure one shared Bluesky
  account with `atproto_bridge_identifier` + `atproto_bridge_app_password`
  (env `KNOTIA_ATPROTO_BRIDGE_IDENTIFIER` / `KNOTIA_ATPROTO_BRIDGE_APP_PASSWORD`,
  runtime admin settings). The adapter lazily logs it into its PDS (session
  stays in memory; the app password comes from settings/env only). When a
  local user has no verified linked AT Protocol identity, the activity router
  publishes their public text posts through this bridge (explicit `targets:
  ["atproto"]` or legacy posts when configured). The bridge text appends
  `\\n\\n— <display> (<handle>) via KNOTIA`; if the result would exceed 300
  graphemes or 3000 bytes, the content is truncated at grapheme boundaries
  with `…` and the delivery note reports the truncation. Media, polls and
  quotes are refused for the bridge with a clear reason. Users with a linked
  identity and PDS session continue to post as themselves.
- **Bridge status:** `GET /api/v1/bridges` reports `atproto.configured` and
  the bridge handle/identifier without exposing credentials.
- **Not yet:** full OAuth (DPoP/PKCE) flow, record replacement/editing,
  media uploads, and per-user image/video embeds through the bridge.'''
assert old in s
new='''- **AT Protocol architecture (v0.8.23 clarification):** AT Protocol is not a
  single Bluesky server. Each account has a DID and a **PDS** (Personal Data
  Server, advertised as `#atproto_pds` in the DID document). Writing a record
  with `com.atproto.repo.createRecord` to that PDS is "posting to AT
  Protocol". AppViews such as Bluesky (`public.api.bsky.app`) and Blacksky
  (`api.blacksky.community`) index the shared AT Protocol network and present
  those records; there is no separate per-AppView publish endpoint. KNOTIA
  resolves the PDS from the handle/DID and never hardcodes bsky.social for
  writes, so Bluesky, Blacksky, and self-hosted PDS accounts all work with
  the same `app.bsky.feed.post` write. Blacksky's custom AppView-hosted
  community posts (`community.blacksky.feed.*`) are a separate private
  lexicon stored at the AppView rather than a PDS, and are not implemented.
- **Instance bridge (v0.8.22, PDS override v0.8.23):** operators can configure
  one shared AT Protocol account with `atproto_bridge_identifier` +
  `atproto_bridge_app_password` + optional `atproto_bridge_pds` (env
  `KNOTIA_ATPROTO_BRIDGE_IDENTIFIER` / `KNOTIA_ATPROTO_BRIDGE_APP_PASSWORD` /
  `KNOTIA_ATPROTO_BRIDGE_PDS`, runtime admin settings). The adapter lazily logs
  it into its PDS (session stays in memory; the password comes from
  settings/env only). When `atproto_bridge_pds` is empty the PDS comes from the
  DID document `#atproto_pds` service; setting it allows non-standard or
  self-hosted PDS deployments (for example a Blacksky PDS) to be targeted
  explicitly. When a local user has no verified linked AT Protocol identity,
  the activity router publishes their public text posts through this bridge
  (explicit `targets: ["atproto"]` or legacy posts when configured). The
  bridge text appends `\\n\\n— <display> (<handle>) via KNOTIA`; if the result
  would exceed 300 graphemes or 3000 bytes, the content is truncated at
  grapheme boundaries with `…` and the delivery note reports the truncation.
  Media, polls and quotes are refused for the bridge with a clear reason.
  Users with a linked identity and PDS session continue to post as themselves.
- **Bridge status:** `GET /api/v1/bridges` reports `atproto.configured`,
  the bridge handle/identifier and the resolved `pds` URL without exposing
  credentials.
- **Not yet:** full OAuth (DPoP/PKCE) flow, record replacement/editing,
  media uploads, per-user image/video embeds through the bridge, and
  Blacksky/AppView-specific custom lexicons (`community.blacksky.feed.*`).'''
s=s.replace(old,new,1)
s=s.replace('''- The instance bridge requires an operator-provided Bluesky account/app
  password; there is no way to publish to Bluesky without an account. Bridge
  posts are attributed to the bridge account with a `via KNOTIA` suffix and
  are text-only. Overlong text is truncated to respect the 300-grapheme /
  3000-byte limit.''','''- AT Protocol publishing requires an account on some PDS (Bluesky,
  Blacksky, or self-hosted); there is no account-less global write. The
  instance bridge requires one operator-provided PDS account and password.
  Bridge posts are attributed to the bridge account with a `via KNOTIA` suffix
  and are text-only. Overlong text is truncated to respect the 300-grapheme /
  3000-byte limit.
- Whether a given AppView (Bluesky, Blacksky, etc.) displays a PDS record is
  up to that AppView's indexing and moderation rules; KNOTIA writes the
  standard AT Protocol record to the PDS and cannot force a particular
  AppView to surface it. Blacksky's AppView-only community posts are not
  standard PDS records and are not supported by KNOTIA.''',1)
io.open(p,'w',encoding='utf-8',newline='\n').write(s)

p='docs/roadmap.md'
s=io.open(p,encoding='utf-8').read()
s=s.replace('## v0.8.22 — Major update: zero-setup Nostr/AT Protocol bridges & immediate Concrnt timeline ingestion (current)','## v0.8.22 — Major update: zero-setup Nostr/AT Protocol bridges & immediate Concrnt timeline ingestion')
old='''## Later

- [ ] Additional migration polish (remote ActivityPub alsoKnownAs setup guidance, moving media/DMs)
- [ ] Matrix E2EE decryption and full incremental sync (browser room joining and writes shipped in v0.8.20)
'''
assert old in s
new='''## v0.8.23 — AT Protocol PDS generalization (Bluesky / Blacksky / self-hosted) (current)

- [x] Clarified and generalized AT Protocol publishing as PDS-record writes (`com.atproto.repo.createRecord` of `app.bsky.feed.post`), not a Bluesky-only API; UI/status/error wording updated from Bluesky-specific to AT Protocol/PDS
- [x] Optional `atproto_bridge_pds` / `KNOTIA_ATPROTO_BRIDGE_PDS` override (runtime admin setting) for non-standard or self-hosted PDS deployments; blank continues to use `#atproto_pds` from the DID document
- [x] `GET /api/v1/bridges` now includes the resolved/configured bridge `pds` URL; Settings → 連携・Identity displays handle @ PDS
- [x] Tests: bridge publish through an explicit arbitrary/custom PDS using DID identifier; existing PDS/session/bridge tests; full checks
- [x] Spec/README/env/release notes `server/release/releases/0.8.23.json` (including Blacksky standard posts vs AppView-only `community.blacksky.feed.*`)

## Later

- [ ] Additional migration polish (remote ActivityPub alsoKnownAs setup guidance, moving media/DMs)
- [ ] Matrix E2EE decryption and full incremental sync (browser room joining and writes shipped in v0.8.20)
- [ ] Blacksky/AppView-specific custom lexicons and private community posts
'''
s=s.replace(old,new,1)
io.open(p,'w',encoding='utf-8',newline='\n').write(s)

p='README.md'
s=io.open(p,encoding='utf-8').read()
old='> **Status:** v0.8.22 — **zero-setup Nostr/AT Protocol bridges & immediate Concrnt ingestion**:'
assert old in s
s=s.replace(old,'> **Status:** v0.8.23 — **AT Protocol PDS generalization**: AT Protocol posting is now clearly PDS-level (standard records written to the account\'s PDS via DID discovery; works with Bluesky, Blacksky, or self-hosted PDS) rather than Bluesky-specific. Added optional `atproto_bridge_pds` override and `pds` in `GET /api/v1/bridges`, plus updated UI wording and docs (Blacksky AppView-only `community.blacksky.feed.*` posts remain unsupported). v0.8.22 — **zero-setup Nostr/AT Protocol bridges & immediate Concrnt ingestion**:',1)
io.open(p,'w',encoding='utf-8',newline='\n').write(s)

p='README.ja.md'
s=io.open(p,encoding='utf-8').read()
old='> **ステータス:** v0.8.22 — **Nostr / AT Protocol の設定なし自動投稿ブリッジと Concrnt 即時取り込み**を追加しました。'
assert old in s
s=s.replace(old,'> **ステータス:** v0.8.23 — **AT Protocol の PDS 一般対応**: AT Protocol 投稿は Bluesky 専用 API ではなく、アカウントの DID ドキュメントから解決した PDS に標準レコード（`app.bsky.feed.post`）を書き込む方式であることを明確化し、Bluesky・Blacksky・自前 PDS のいずれでも動作するよう表示・文言・仕様を一般化しました。任意の `atproto_bridge_pds` 上書き設定と `GET /api/v1/bridges` の `pds` 表示を追加（Blacksky の AppView 専用 `community.blacksky.feed.*` 投稿は別レキシコン・AppView 保存のため未対応）。v0.8.22 — **Nostr / AT Protocol の設定なし自動投稿ブリッジと Concrnt 即時取り込み**を追加しました。',1)
io.open(p,'w',encoding='utf-8',newline='\n').write(s)
print('0823c ok')
