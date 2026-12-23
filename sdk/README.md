# @knotia/sdk (v0.2)

Dependency-free TypeScript client for the KNOTIA REST API v1.

## Quick start

```ts
import { KnotiaClient, KnotiaApiError } from '@knotia/sdk';

const client = new KnotiaClient({
  baseUrl: 'https://knotia.example',
  token: process.env.KNOTIA_TOKEN // API token from POST /api/v1/auth/tokens
});

const meta = await client.meta();
const { posts } = await client.timeline({ scope: 'global', protocol: 'concrnt', limit: 20 });

const created = await client.createPost({
  content: 'Hello from the SDK',
  visibility: 'public',
  targets: ['knotia', 'activitypub', 'concrnt']
});

// Delete and inspect cross-service deletion results (KNP/AP/ATProto/Nostr bridge).
const deleted = await client.deletePost(created.post.id);
console.log(deleted.deliveries);
```

## Authentication

- **API token (recommended for scripts / third-party clients):**
  create one with `POST /api/v1/auth/tokens` (or in Settings → 認証・API) and pass it as
  `new KnotiaClient({ token })` / `client.setToken(token)`. Requests send
  `Authorization: Bearer <token>`.
- **Session cookie (browser):** `login()` stores the HttpOnly session cookie;
  requests use `credentials: 'include'` automatically.

## Covered API groups

- Discovery: `health`, `meta`, `capabilities`, `updates`
- Auth: `register`, `login`, `logout`, `me`, `listTokens`, `createToken`, `revokeToken`
- Accounts/profiles: `listAccounts`, `getAccount`, `updateProfile`, `accountPosts`,
  `following`, `followers`, `listIdentities`, `linkIdentity`, `exportAccount`, `importAccount`,
  `importAccountRemote({source_url, token})`
- Timeline: `timeline({scope, protocol, community, limit})`, `timelineViews` CRUD/reorder, `streamUrl`
- Posts: `createPost({targets})`, `getPost`, `updatePost`, `deletePost` (returns delete results),
  `reply`, `thread`, `postRevisions`, `like`, `react`, `repost`, `votePoll`,
  `postCrossposts`, `registerCrosspost`, `crossposts`, `registerStandaloneCrosspost`,
  `deleteCrosspostEntry`, `deleteCrosspostRemote`
- Media: `uploadMedia(Blob, filename)`, `listMedia`, `deleteMedia`
- Social: `search`, `trends`, `follow`, `unfollow`, `notifications`, `markNotificationsRead`,
  `markNotificationRead`, `deliveries`, `bookmarks`, `bookmarkPost`, `unbookmarkPost`
- DMs: `dmConversations`, `getDMConversation`, `createDMConversation`, `dmMessages`, `sendDM`,
  `markDMRead`, `deleteDMMessage`
- Drafts/lists/feeds: drafts CRUD + publish, lists + members + timeline, saved searches, feeds + OPML
- Feedback/announcements
- Integrations: `bridges`, `atprotoSessionStatus`, `createATProtoSession`, `publishNostrEvent`,
  `nostrBridgePost`, `concrntCommunities`, `concrntCommit`, `matrixRooms`

All errors throw `KnotiaApiError` with `code`, `message` and `status`.

## Development

```bash
npm run typecheck
npm test
```
