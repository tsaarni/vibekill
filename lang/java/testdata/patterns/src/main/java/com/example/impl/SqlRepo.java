package com.example.impl;

import com.example.repo.Repo;

public class SqlRepo implements Repo {
	@Override
	public void save(String id) {
		System.out.println("save:" + id);
	}
}
