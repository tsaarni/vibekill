package com.example.impl;

import java.io.IOException;

@SuppressWarnings("unchecked")
public class Service {
	private Logger log;
	private Catalog catalog;

	public void run(String name) throws IOException {
		// NOPMD
		try {
			work();
		} catch (IllegalArgumentException e) {
		}
		try {
			work();
		} catch (IOException e) {
			log.error("boom", e);
			throw e;
		}
		try {
			work();
		} catch (IllegalStateException e) {
			catalog.record(e);
			throw e;
		}
		try {
			work();
		} catch (RuntimeException e) {
			e.printStackTrace();
			throw new RuntimeException("failed to run " + name, e);
		}
	}

	private void work() throws IOException {}
}
