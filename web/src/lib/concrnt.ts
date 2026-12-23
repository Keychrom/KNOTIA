import { secp256k1 } from '@noble/curves/secp256k1.js';
import { keccak_256 } from '@noble/hashes/sha3.js';
import { sha256 } from '@noble/hashes/sha2.js';
import { ripemd160 } from '@noble/hashes/legacy.js';
import { HDKey } from '@scure/bip32';
import { mnemonicToSeedSync, validateMnemonic } from '@scure/bip39';
import { wordlist as englishWordlist } from '@scure/bip39/wordlists/english.js';
import { wordlist as japaneseWordlist } from '@scure/bip39/wordlists/japanese.js';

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

// deriveConcrntCKID derives the CIP-13 subkey identifier (bech32 "cck1...").
export function deriveConcrntCKID(privHex: string): string {
	const priv = hexToBytes(cleanHex(privHex));
	const pub = secp256k1.getPublicKey(priv, true);
	const hash = ripemd160(sha256(pub));
	return bech32Encode('cck', hash);
}

export type ConcrntCredential =
	| { kind: 'master'; ccid: string; privHex: string; domain?: string }
	| { kind: 'subkey'; ccid: string; privHex: string; ckid: string; domain: string };

// parseConcrntCredential accepts the credentials Concrnt users actually have:
// - 12/24-word BIP39 master recovery phrase (English or Japanese)
// - legacy 64-hex master private key
// - "concrnt-subkey <hex> <ccid>@<domain> ..." session token issued by Concrnt clients
export function parseConcrntCredential(input: string): ConcrntCredential {
	const raw = input.trim();
	if (!raw) throw new Error('Concrnt のキーが入力されていません');
	if (raw.startsWith('concrnt-subkey') || raw.startsWith('concurrent-subkey')) {
		// v2 Concrnt: "concrnt-subkey <subkey-hex> <account-ccid>@<domain> -"
		// v1 legacy:   "concurrent-subkey <subkey-hex> <account-ccid>@<domain> <name>"
		// The CCID in the token is the account (master) CCID; the CKID is derived
		// from the subkey public key.
		const match = raw.match(/^(?:concrnt-subkey|concurrent-subkey)\s+([0-9a-fA-F]{64})\s+([^@\s]+)@([^\s]+)/);
		if (!match) throw new Error('concrnt-subkey の形式が正しくありません');
		const privHex = cleanHex(match[1]);
		const ccid = match[2].toLowerCase();
		if (!/^con1[0-9a-z]+$/.test(ccid)) {
			throw new Error('サブキー文字列の CCID が正しくありません');
		}
		let ckid = '';
		try {
			ckid = deriveConcrntCKID(privHex);
		} catch {
			throw new Error('サブキーが無効です');
		}
		return {
			kind: 'subkey',
			ccid,
			privHex,
			ckid,
			domain: match[3]
		};
	}
	const hexMatch = raw.match(/^(?:0x)?([0-9a-fA-F]{64})$/);
	if (hexMatch) {
		const privHex = cleanHex(hexMatch[1]);
		try {
			return { kind: 'master', ccid: deriveConcrntCCID(privHex), privHex };
		} catch {
			throw new Error('秘密鍵が無効です');
		}
	}
	const normalized = raw.normalize('NFKD').trim().replace(/\s+/g, ' ');
	const words = normalized.split(' ');
	if (words.length === 12 || words.length === 24) {
		const valid =
			validateMnemonic(normalized, englishWordlist) ||
			validateMnemonic(normalized, japaneseWordlist) ||
			validateMnemonic(normalized.toLowerCase(), englishWordlist);
		if (!valid) {
			throw new Error('リカバリーフレーズの単語またはチェックサムが正しくありません');
		}
		const seed = mnemonicToSeedSync(normalized);
		const node = HDKey.fromMasterSeed(seed).derive("m/44'/118'/0'/0/0");
		if (!node.privateKey) throw new Error('マスターキーを導出できませんでした');
		const privHex = bytesToHex(node.privateKey);
		return { kind: 'master', ccid: deriveConcrntCCID(privHex), privHex };
	}
	throw new Error('Concrnt のリカバリーフレーズ、concrnt-subkey、または 64桁 hex を入力してください');
}

export function isValidConcrntCredential(input: string): boolean {
	try {
		parseConcrntCredential(input);
		return true;
	} catch {
		return false;
	}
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
		type: 'concrnt-ecrecover-direct' | 'concrnt-ecrecover-subkey';
		signature: string;
		key?: string;
	};
}

// signConcrntDocument signs the exact JSON serialization of a Concrnt document
// with Keccak256 + secp256k1 ECDSA and returns the SignedDocument envelope.
// Master credentials produce concrnt-ecrecover-direct; Concrnt subkey session
// tokens produce concrnt-ecrecover-subkey with the Enact document URI.
export function recoverConcrntSigner(signed: ConcrntSignedDocument): {
	publicKeyHex: string;
	ccid: string;
	ckid: string;
} {
	const sigHex = signed.proof.signature.toLowerCase();
	if (!/^[0-9a-f]{130}$/.test(sigHex)) throw new Error('署名の形式が正しくありません');
	const digest = keccak_256(new TextEncoder().encode(signed.document));
	const sig = secp256k1.Signature.fromHex(sigHex.slice(0, 128));
	const recovery = parseInt(sigHex.slice(128, 130), 16) & 1;
	const pub = sig.addRecoveryBit(recovery).recoverPublicKey(digest).toBytes(true);
	const hash = ripemd160(sha256(pub));
	return {
		publicKeyHex: bytesToHex(pub),
		ccid: bech32Encode('con', hash),
		ckid: bech32Encode('cck', hash)
	};
}

export function signConcrntDocument(
	document: unknown,
	credential: ConcrntCredential | string
): ConcrntSignedDocument {
	const cred = typeof credential === 'string' ? parseConcrntCredential(credential) : credential;
	const documentString = JSON.stringify(document);
	const digest = keccak_256(new TextEncoder().encode(documentString));
	const priv = hexToBytes(cred.privHex);
	const raw = secp256k1.sign(digest, priv, { prehash: false, format: 'recovered' });
	// @noble/curves encodes recovered signatures as [recovery, r, s]; Concrnt
	// CIP-0 expects 65-byte (r, s, v) hex with v in {0, 1}.
	const ordered = new Uint8Array(65);
	ordered.set(raw.slice(1), 0);
	ordered[64] = raw[0] & 1;
	const signature = bytesToHex(ordered);
	if (cred.kind === 'subkey') {
		return {
			document: documentString,
			proof: {
				type: 'concrnt-ecrecover-subkey',
				signature,
				key: `cckv://${cred.ccid}/keys/${cred.ckid}`
			}
		};
	}
	return {
		document: documentString,
		proof: {
			type: 'concrnt-ecrecover-direct',
			signature
		}
	};
}
