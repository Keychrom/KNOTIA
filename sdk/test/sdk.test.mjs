import test from 'node:test';
import assert from 'node:assert/strict';
import { KnotiaClient, KnotiaApiError } from '../src/index.ts';

function mockFetch(handler) {
	const calls = [];
	const original = globalThis.fetch;
	globalThis.fetch = async (url, init = {}) => {
		calls.push({ url: String(url), init });
		return handler(String(url), init);
	};
	return {
		calls,
		restore() {
			globalThis.fetch = original;
		}
	};
}

function jsonResponse(body, status = 200) {
	return new Response(JSON.stringify(body), {
		status,
		headers: { 'Content-Type': 'application/json' }
	});
}

test('Bearer token, timeline query and create post targets', async () => {
	const mock = mockFetch((url) => {
		if (url.includes('/api/v1/timeline')) return jsonResponse({ posts: [], count: 0 });
		return jsonResponse({ post: { id: 'p1' }, deliveries: [] }, 201);
	});
	try {
		const client = new KnotiaClient({ baseUrl: 'https://knotia.example/', token: 'ktk_abc' });
		await client.timeline({ scope: 'global', protocol: 'concrnt', community: 'cckv://c', limit: 5 });
		assert.equal(mock.calls[0].url, 'https://knotia.example/api/v1/timeline?scope=global&protocol=concrnt&community=cckv%3A%2F%2Fc&limit=5');
		assert.equal(mock.calls[0].init.headers.Authorization, 'Bearer ktk_abc');
		assert.equal(mock.calls[0].init.headers['Content-Type'], 'application/json');

		const res = await client.createPost({ content: 'hello', targets: ['knotia', 'concrnt'] });
		assert.equal(res.post.id, 'p1');
		const sent = JSON.parse(mock.calls[1].init.body);
		assert.deepEqual(sent.targets, ['knotia', 'concrnt']);
		assert.equal(sent.visibility, 'public');

		client.setToken(null);
		await client.meta();
		assert.equal(mock.calls[2].init.headers.Authorization, undefined);
	} finally {
		mock.restore();
	}
});

test('delete post returns cross-service deletion results and crossposts API', async () => {
	const mock = mockFetch((url, init) => {
		if (String(url).endsWith('/crossposts') && init.method === 'POST') {
			return jsonResponse({ crosspost: { id: 'd1', protocol: 'matrix', remote_id: '$ev', target: '!room:test', created_at: 'now' }, created: true }, 201);
		}
		if (String(url).includes('/crossposts')) {
			return jsonResponse({ crossposts: [{ id: 'd1', protocol: 'matrix', remote_id: '$ev', target: '!room:test' }], count: 1 });
		}
		return jsonResponse({ post_id: 'p1', deleted: true, deliveries: [{ id: 'd2', protocol: 'atproto', capability: 'delete', status: 'delivered' }] });
	});
	try {
		const client = new KnotiaClient({ baseUrl: 'https://knotia.example', token: 'tk' });
		const registered = await client.registerCrosspost('p1', { protocol: 'matrix', remote_id: '$ev', target: '!room:test' });
		assert.equal(registered.created, true);
		const list = await client.postCrossposts('p1');
		assert.equal(list.count, 1);
		const deleted = await client.deletePost('p1');
		assert.equal(deleted.deleted, true);
		assert.equal(deleted.deliveries[0].protocol, 'atproto');
		assert.ok(mock.calls.at(-1).url.endsWith('/api/v1/posts/p1?results=1'));
		assert.equal(mock.calls.at(-1).init.method, 'DELETE');
	} finally {
		mock.restore();
	}
});

test('media upload uses FormData without JSON content-type and surfaces API errors', async () => {
	const mock = mockFetch((url, init) => {
		if (String(url).endsWith('/api/v1/media')) {
			assert.ok(init.body instanceof FormData);
			assert.equal(init.headers['Content-Type'], undefined);
			return jsonResponse({ media: { id: 'm1' }, url: '/media/m1' }, 201);
		}
		return jsonResponse({ error: { code: 'forbidden', message: 'nope' } }, 403);
	});
	try {
		const client = new KnotiaClient({ baseUrl: 'https://knotia.example', token: 'tk' });
		const uploaded = await client.uploadMedia(new Blob(['x'], { type: 'image/png' }), 'pixel.png');
		assert.equal(uploaded.url, '/media/m1');
		await assert.rejects(
			() => client.deletePost('p1'),
			(err) => err instanceof KnotiaApiError && err.code === 'forbidden' && err.status === 403
		);
	} finally {
		mock.restore();
	}
});

test('standalone crossposts and remote handover methods', async () => {
	const mock = mockFetch((url, init) => {
		if (url.endsWith('/api/v1/crossposts') && init.method === 'POST') {
			return jsonResponse({ crosspost: { id: 'c1', protocol: 'nostr', remote_id: 'ev1', target: 'personal:pk' }, created: true }, 201);
		}
		if (url.endsWith('/api/v1/crossposts')) {
			return jsonResponse({ crossposts: [{ id: 'c1', protocol: 'nostr', remote_id: 'ev1' }], count: 1 });
		}
		if (url.endsWith('/api/v1/crossposts/c1/delete')) {
			return jsonResponse({ deleted: true, accepted_relays: 2, total_relays: 2 });
		}
		if (url.endsWith('/api/v1/accounts/me/import/remote')) {
			return jsonResponse({ account: { id: 'a1', username: 'alice' }, imported: { posts: 1 }, errors: [], dm_unmatched_peers: ['@bob@old.example'] });
		}
		return jsonResponse({});
	});
	try {
		const client = new KnotiaClient({ baseUrl: 'https://knotia.example', token: 'tk' });
		const reg = await client.registerStandaloneCrosspost({ protocol: 'nostr', remote_id: 'ev1', target: 'personal:pk' });
		assert.equal(reg.created, true);
		const listed = await client.crossposts();
		assert.equal(listed.count, 1);
		const deleted = await client.deleteCrosspostRemote('c1');
		assert.equal(deleted.deleted, true);
		const handover = await client.importAccountRemote({ source_url: 'https://old.example', token: 'ks_old' });
		assert.equal(handover.imported.posts, 1);
		assert.deepEqual(handover.dm_unmatched_peers, ['@bob@old.example']);
		const sent = JSON.parse(mock.calls.at(-1).init.body);
		assert.equal(sent.source_url, 'https://old.example');
	} finally {
		mock.restore();
	}
});
