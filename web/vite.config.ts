import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';

const API_TARGET = 'http://127.0.0.1:8787';

export default defineConfig({
	plugins: [sveltekit()],
	server: {
		port: 5173,
		proxy: {
			'/api': API_TARGET,
			'/knp': API_TARGET,
			'/.well-known': API_TARGET,
			'/healthz': API_TARGET
		}
	}
});
