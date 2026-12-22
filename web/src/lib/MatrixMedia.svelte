<script lang="ts">
	import { matrixErrorText, type MatrixClient } from './matrix';

	let {
		client,
		mxc,
		mimetype,
		filename,
		width,
		height
	}: {
		client: MatrixClient;
		mxc: string;
		mimetype?: string;
		filename?: string;
		width?: number;
		height?: number;
	} = $props();

	let url = $state('');
	let loading = $state(true);
	let error = $state('');

	$effect(() => {
		const activeClient = client;
		const activeMxc = mxc;
		let cancelled = false;
		let objectUrl = '';
		loading = true;
		error = '';
		url = '';
		(async () => {
			try {
				objectUrl = await activeClient.downloadMedia(activeMxc);
				if (cancelled) {
					URL.revokeObjectURL(objectUrl);
					return;
				}
				url = objectUrl;
			} catch (e) {
				if (!cancelled) error = matrixErrorText(e);
			} finally {
				if (!cancelled) loading = false;
			}
		})();
		return () => {
			cancelled = true;
			if (objectUrl) URL.revokeObjectURL(objectUrl);
			url = '';
		};
	});

	const isImage = $derived((mimetype ?? '').startsWith('image/'));
	const isVideo = $derived((mimetype ?? '').startsWith('video/'));
	const isAudio = $derived((mimetype ?? '').startsWith('audio/'));
</script>

{#if loading}
	<span class="muted small">メディアを読み込み中…</span>
{:else if error}
	<span class="muted small" title={error}>メディアを読み込めませんでした</span>
{:else if url}
	{#if isImage}
		<img src={url} alt={filename ?? 'Matrix image'} width={width} height={height} loading="lazy" />
	{:else if isVideo}
		<!-- svelte-ignore a11y_media_has_caption -->
		<video src={url} controls preload="metadata"></video>
	{:else if isAudio}
		<audio src={url} controls preload="metadata"></audio>
	{:else}
		<a href={url} download={filename ?? 'file'}>{filename ?? 'ファイルをダウンロード'}</a>
	{/if}
{/if}

<style>
	img,
	video {
		display: block;
		max-width: 100%;
		max-height: 380px;
		border-radius: 10px;
		margin-top: 6px;
	}
	audio {
		display: block;
		width: 100%;
		max-width: 420px;
		margin-top: 6px;
	}
	a {
		color: var(--accent, #4f8cff);
	}
</style>
