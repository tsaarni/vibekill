package com.example.impl;

public class ServiceTest {
	@Disabled
	public void testOne() {}

	@Ignore
	public void testTwo() {}

	@Test(enabled = false)
	public void testThree() {}

	@Test(enabled = true)
	public void testFour() {
		try {
			run();
		} catch (Exception e) {}
	}

	private void run() {}
}
