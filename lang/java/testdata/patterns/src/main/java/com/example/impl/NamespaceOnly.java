package com.example.impl;

public class NamespaceOnly {
	public static void run() {
		System.out.println("hi");
	}

	public static int forward(int a, int b) {
		return target(a, b);
	}

	public static int target(int a, int b) {
		return a + b + tinyHelper(a);
	}

	private static int tinyHelper(int x) {
		return x + 1;
	}

	@Deprecated
	private static void frameworkHook() {
		System.out.println("hook");
	}
}
