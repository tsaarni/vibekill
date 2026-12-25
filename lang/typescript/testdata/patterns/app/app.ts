export function open(path: string, flags: number): void {
	openInternal(path, flags);
}

export const forward = (path: string, flags: number) => openInternal(path, flags);

export function close(path: string): void {
	openInternal(path, 0);
}

function openInternal(path: string, flags: number): number {
	return helper(path) + flags;
}

function helper(path: string): number {
	return path.length;
}

export interface Store {
	load(): void;
}

export class MemoryStore implements Store {
	load(): void {}
}

export interface Cache {
	get(): string;
}

export class A implements Cache {
	constructor(private value: string) {}
	get(): string {
		return this.value;
	}
}

export class B implements Cache {
	constructor(private value: string) {}
	get(): string {
		return this.value;
	}
}

export function load(): void {
	try {
		open("x", 0);
	} catch (err) {
		console.error("load:", err);
		throw err;
	}
	try {
		open("y", 0);
	} catch (err) {}
	throw new Error("failed to load config");
}

export function lint(): number {
	// @ts-ignore
	const x: number = 1;
	// eslint-disable-next-line no-console
	console.log(x);
	return x;
}

function longHelper(): number {
	const a = 1;
	const b = 2;
	return a + b;
}

export function useLong(): number {
	return longHelper() * 2;
}

export class MathHelpers {
	add(a: number, b: number): number {
		return a + b;
	}
}

export class BaseService {
	protected id = 1;
}

export class DerivedService extends BaseService {
	ping(): number {
		return this.id;
	}
}

export function fetchQuietly(p: Promise<string>): void {
	p.catch(() => {});
	p.catch(() => null);
	p.catch(() => "fallback");
}

function init(): void {
	console.log("ready");
}

export function start(): number {
	init();
	return 1 + longHelper();
}

export class Greeter {
	greet(): string {
		return "hello";
	}
}

export class LoudGreeter extends app.Greeter<string> {}
