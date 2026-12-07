package com.example.impl;

public record Point(int x, int y) {
	public int sum() {
		return x + y;
	}
}
