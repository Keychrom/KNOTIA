<script lang="ts">
	import { onDestroy, tick } from 'svelte';

	type Grecaptcha = {
		ready?: (cb: () => void) => void;
		render?: (el: HTMLElement, opts: Record<string, unknown>) => number;
		execute?: (siteKey: string, opts: Record<string, unknown>) => Promise<string>;
		reset?: (id?: number) => void;
	};
	type Turnstile = {
		render: (el: HTMLElement, opts: Record<string, unknown>) => string;
		remove?: (id: string) => void;
	};

	let {
		provider,
		siteKey,
		mode = 'v2',
		action = 'login',
		onToken,
		onError
	}: {
		provider: string;
		siteKey: string;
		mode?: string;
		action?: string;
		onToken: (token: string) => void;
		onError?: (message: string) => void;
	} = $props();

	let container: HTMLDivElement | undefined = $state();
	let widgetId: string | number | undefined;
	let destroyed = false;
	let runId = 0;

	function getGrecaptcha(): Grecaptcha | undefined {
		return (window as unknown as { grecaptcha?: Grecaptcha }).grecaptcha;
	}

	function getTurnstile(): Turnstile | undefined {
		return (window as unknown as { turnstile?: Turnstile }).turnstile;
	}

	function loadScript(id: string, url: string): Promise<void> {
		if (typeof document === 'undefined') return Promise.resolve();
		const existing = document.getElementById(id) as HTMLScriptElement | null;
		if (existing) {
			if (existing.dataset.loaded === '1') return Promise.resolve();
			if (existing.dataset.failed === '1') return Promise.reject(new Error('CAPTCHA スクリプトの読み込みに失敗しました'));
			return new Promise((resolve, reject) => {
				const started = Date.now();
				const timer = window.setInterval(() => {
					if (existing.dataset.loaded === '1') {
						window.clearInterval(timer);
						resolve();
					} else if (existing.dataset.failed === '1' || Date.now() - started > 12000) {
						window.clearInterval(timer);
						reject(new Error('CAPTCHA スクリプトの読み込みに失敗しました'));
					}
				}, 100);
			});
		}
		return new Promise((resolve, reject) => {
			const script = document.createElement('script');
			script.id = id;
			script.src = url;
			script.async = true;
			script.defer = true;
			script.onload = () => {
				script.dataset.loaded = '1';
				resolve();
			};
			script.onerror = () => {
				script.dataset.failed = '1';
				reject(new Error('CAPTCHA スクリプトの読み込みに失敗しました'));
			};
			document.head.appendChild(script);
		});
	}

	function waitFor<T>(fn: () => T | undefined | null | false, timeoutMs = 12000): Promise<T> {
		return new Promise((resolve, reject) => {
			const started = Date.now();
			const check = () => {
				try {
					const value = fn();
					if (value) {
						resolve(value as T);
						return;
					}
				} catch {
					// not ready yet
				}
				if (Date.now() - started > timeoutMs) {
					reject(new Error('CAPTCHA の初期化がタイムアウトしました'));
					return;
				}
				window.setTimeout(check, 100);
			};
			check();
		});
	}

	function effectiveTheme(): 'dark' | 'light' {
		return typeof document !== 'undefined' && document.documentElement.dataset.theme === 'light'
			? 'light'
			: 'dark';
	}

	async function renderWidget(run: number) {
		if (!provider || !siteKey) return;
		onToken('');
		await tick();
		if (destroyed || run !== runId || !container) return;
		try {
			if (provider === 'recaptcha') {
				const isV3 = mode === 'v3';
				const scriptId = isV3 ? `recaptcha-v3-${siteKey}` : 'recaptcha-v2-api';
				const scriptUrl = isV3
					? `https://www.google.com/recaptcha/api.js?render=${encodeURIComponent(siteKey)}`
					: 'https://www.google.com/recaptcha/api.js?render=explicit&hl=ja';
				await loadScript(scriptId, scriptUrl);
				const grecaptcha = await waitFor(() => getGrecaptcha());
				if (destroyed || run !== runId) return;
				if (isV3) {
					if (!grecaptcha.execute) throw new Error('reCAPTCHA v3 を初期化できませんでした');
					await new Promise<void>((resolve) => {
						if (grecaptcha.ready) grecaptcha.ready(() => resolve());
						else resolve();
					});
					const token = await grecaptcha.execute(siteKey, { action });
					if (!destroyed && run === runId) onToken(token);
				} else {
					if (!grecaptcha.render) throw new Error('reCAPTCHA を初期化できませんでした');
					widgetId = grecaptcha.render(container, {
						sitekey: siteKey,
						theme: effectiveTheme(),
						callback: (token: string) => {
							if (!destroyed && run === runId) onToken(token);
						},
						'expired-callback': () => {
							if (!destroyed && run === runId) onToken('');
						},
						'error-callback': () => {
							if (!destroyed && run === runId) onError?.('CAPTCHA の認証中にエラーが発生しました');
						}
					});
				}
			} else if (provider === 'turnstile') {
				await loadScript('turnstile-api', 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit');
				const turnstile = await waitFor(() => getTurnstile());
				if (destroyed || run !== runId) return;
				widgetId = turnstile.render(container, {
					sitekey: siteKey,
					theme: effectiveTheme(),
					language: 'ja',
					callback: (token: string) => {
						if (!destroyed && run === runId) onToken(token);
					},
					'expired-callback': () => {
						if (!destroyed && run === runId) onToken('');
					},
					'error-callback': () => {
						if (!destroyed && run === runId) onError?.('CAPTCHA の認証中にエラーが発生しました');
					}
				});
			}
		} catch (e) {
			if (!destroyed && run === runId) {
				onError?.(e instanceof Error ? e.message : 'CAPTCHA を読み込めませんでした');
			}
		}
	}

	$effect(() => {
		const p = provider;
		const key = siteKey;
		const m = mode;
		const a = action;
		if (!p || !key) return;
		destroyed = false;
		const run = ++runId;
		widgetId = undefined;
		if (container) container.innerHTML = '';
		void renderWidget(run);
		return () => {
			destroyed = true;
			runId++;
			try {
				if (p === 'turnstile' && typeof widgetId === 'string') {
					getTurnstile()?.remove?.(widgetId);
				} else if (p === 'recaptcha' && m !== 'v3' && typeof widgetId === 'number') {
					getGrecaptcha()?.reset?.(widgetId);
				}
			} catch {
				// ignore cleanup errors
			}
			widgetId = undefined;
			if (container) container.innerHTML = '';
		};
	});

	onDestroy(() => {
		destroyed = true;
	});
</script>

<div class="captcha-box" data-provider={provider} data-mode={mode}>
	{#if provider === 'recaptcha' && mode === 'v3'}
		<div class="captcha-hint">reCAPTCHA v3 により保護されています</div>
	{:else}
		<div class="captcha-container" bind:this={container}></div>
	{/if}
	<div class="captcha-hint">CAPTCHA によりボットからのアクセスを防止しています</div>
</div>
