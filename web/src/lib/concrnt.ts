import { secp256k1 } from '@noble/curves/secp256k1.js';
import { keccak_256 } from '@noble/hashes/sha3.js';
import { sha256 } from '@noble/hashes/sha2.js';
import { ripemd160 } from '@noble/hashes/legacy.js';

const BECH32_CHARSET = 'qpzry9x8gf2tvdw0s3jn54khce6mua7l';

function bech32Polymod(values: number[]): number {
	const generators = [0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3];
	let chk = 1;
	for (const value of values) {
		const top = chk >>> 25;
		chk = ((chk & 0x1ffffff) << 5) ^ value;
		for (let i = 0; i < 5; i++) {
			if ((top >>> i) & 1) chk ^= generators[i];
		}
	}
	return chk >>> 0;
}

function bech32HrpExpand(hrp: string): number[] {
	const out: number[] = [];
	for (const ch of hrp) out.push(ch.charCodeAt(0) >>> 5);
	out.push(0);
	for (const ch of hrp) out.push(ch.charCodeAt(0) & 31);
	return out;
}

function bech32CreateChecksum(hrp: string, data: number[]): number[] {
	const values = [...bech32HrpExpand(hrp), ...data, 0, 0, 0, 0, 0, 0];
	const mod = bech32Polymod(values) ^ 1;
	const out: number[] = [];
	for (let i = 0; i < 6; i++) out.push((mod >>> (5 * (5 - i))) & 31);
	return out;
}

function convertBits(data: Uint8Array | number[], from: number, to: number, pad: boolean): number[] {
	let acc = 0;
	let bits = 0;
	const out: number[] = [];
	const mask = (1 << to) - 1;
	for (const value of data) {
		acc = (acc << from) | value;
		bits += from;
		while (bits >= to) {
			bits -= to;
			out.push((acc >>> bits) & mask);
		}
	}
	if (pad) {
		while (bits > 0) {
			out.push((acc << (to - bits)) & mask);
			bits -= from;
		}
	}
	return out;
}

export function bech32Encode(hrp: string, data: Uint8Array): string {
	const words = convertBits(data, 8, 5, true);
	const checksum = bech32CreateChecksum(hrp, words);
	return `${hrp}1${[...words, ...checksum].map((v) => BECH32_CHARSET[v]).join('')}`;
}

export function cleanHex(value: string): string {
	return value.trim().replace(/^0x/i, '').toLowerCase();
}

export function isValidConcrntKey(privHex: string): boolean {
	return /^[0-9a-f]{64}$/.test(cleanHex(privHex));
}

function hexToBytes(hex: string): Uint8Array {
	const clean = cleanHex(hex);
	const out = new Uint8Array(clean.length / 2);
	for (let i = 0; i < out.length; i++) out[i] = parseInt(clean.slice(i * 2, i * 2 + 2), 16);
	return out;
}

function bytesToHex(bytes: Uint8Array): string {
	return Array.from(bytes)
		.map((b) => b.toString(16).padStart(2, '0'))
		.join('');
}

// deriveConcrntCCID derives the Concrnt CCID (bech32 "con1..." address) from a
// secp256k1 private key: RIPEMD160(SHA256(compressed public key)).
export function deriveConcrntCCID(privHex: string): string {
	const priv = hexToBytes(cleanHex(privHex));
	const pub = secp256k1.getPublicKey(priv, true);
	const hash = ripemd160(sha256(pub));
	return bech32Encode('con', hash);
}

const CDID_ENCODING = '0123456789abcdefghjkmnpqrstuvwyz';

function base32Encode(bytes: Uint8Array): string {
	let bits = 0;
	let value = 0;
	let output = '';
	for (const b of bytes) {
		value = (value << 8) | b;
		bits += 8;
		while (bits >= 5) {
			output += CDID_ENCODING[(value >>> (bits - 5)) & 31];
			bits -= 5;
		}
	}
	if (bits > 0) output += CDID_ENCODING[(value << (5 - bits)) & 31];
	return output;
}

// newConcrntCDID builds a time-based Concrnt CDID (6-byte big-endian unix ms +
// first 10 bytes of Keccak256(text), base32 encoded).
export function newConcrntCDID(text: string, date: Date): string {
	const bytes = new Uint8Array(16);
	let ms = BigInt(date.getTime());
	for (let i = 5; i >= 0; i--) {
		bytes[i] = Number(ms & 0xffn);
		ms >>= 8n;
	}
	const hash = keccak_256(new TextEncoder().encode(text));
	bytes.set(hash.slice(0, 10), 6);
	return base32Encode(bytes);
}

export interface ConcrntSignedDocument {
	document: string;
	proof: {
		type: 'concrnt-ecrecover-direct';
		signature: string;
	};
}

// signConcrntDocument signs the exact JSON serialization of a Concrnt document
// with Keccak256 + secp256k1 ECDSA and returns the SignedDocument envelope.
export function signConcrntDocument(document: unknown, privHex: string): ConcrntSignedDocument {
	const documentString = JSON.stringify(document);
	const digest = keccak_256(new TextEncoder().encode(documentString));
	const priv = hexToBytes(cleanHex(privHex));
	const raw = secp256k1.sign(digest, priv, { prehash: false, format: 'recovered' });
	// @noble/curves encodes recovered signatures as [recovery, r, s]; Concrnt
	// CIP-0 expects 65-byte (r, s, v) hex with v in {0, 1}.
	const ordered = new Uint8Array(65);
	ordered.set(raw.slice(1), 0);
	ordered[64] = raw[0] & 1;
	return {
		document: documentString,
		proof: {
			type: 'concrnt-ecrecover-direct',
			signature: bytesToHex(ordered)
		}
	};
}
