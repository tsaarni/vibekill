package com.example.billing;

// === Helpers ===

/**
 * Calculates invoice totals with regional tax rules.
 */
@Deprecated
public class Bad {
	private int base;

	/**
	 * Computes the invoice total including regional tax rules.
	 */
	@Deprecated
	public int computeTotal(int subtotal, int rate) {
		// return subtotal
		return subtotal * (100 + rate) / 100;
	}

	/**
	 * Gets the user name.
	 */
	public String getUserName(String user) {
		return user;
	}

	/**
	 * This doc comment is intentionally written to be much longer than the
	 * maximum allowed word count for a regular Javadoc comment so that the
	 * comment length check flags it cleanly during verification.
	 */
	public int longDoc(int x) {
		return x + 1;
	}

	/**
	 * Runs billing steps with an overly verbose body comment.
	 */
	public int longBodyComment(int x) {
		// This inline comment inside the method body explains way too much
		// background history and exceeds the twenty-five word limit allowed
		// for body comments in vibekill configuration defaults.
		int a = x + 1;
		int b = a * 2;
		int c = b + 3;
		int d = c + 4;
		int e = d + 5;
		int f = e + 6;
		int g = f + 7;
		int h = g + 8;
		int i = h + 9;
		int j = i + 10;
		int k = j + 11;
		int l = k + 12;
		return l;
	}

	/**
	 * Narrates every single line.
	 */
	public int overCommented(int x) {
		// step one
		int a = x + 1;
		// step two
		int b = a * 2;
		// step three
		int c = b - 1;
		// step four
		return c;
	}

	@Override
	public int complexOverride(int x) {
		if (x < 0) {
			return -1;
		}
		if (x == 0) {
			return 0;
		}
		if (x == 1) {
			return 1;
		}
		if (x == 2) {
			return 2;
		}
		return x * 2;
	}

	public int longUndocumented(int a, int b) {
		int c = a + b;
		int d = c * 2;
		int e = d - 1;
		int f = e + a;
		return f;
	}
}
