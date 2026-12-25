package p

import (
	"errors"
	"fmt"
	"log"
)

type T struct{ name string }

func (t *T) GetName() string { return t.name } // pattern/getter

func (t *T) Name() string { return t.name }

func Open(path string, flags int) error { return open(path, flags) } // pattern/pass-through

func Close(path string) error { return open(path, 0) }

func open(path string, flags int) error {
	return helper(path) // helper is single-use
}

func helper(path string) error { return nil }

const limit = 10 // single-use-const

const shared = 1

func useShared() int { return shared + shared + limit }

type Store interface{ Load() } // pattern/one-impl-interface

type store struct{}

func (store) Load() {} // store is an empty struct with methods

type Cache interface{ Get() }

type a struct{ x int }
type b struct{ x int }

func (a) Get() {}
func (b) Get() {}

func Set(v bool)             {} // bool-param
func Many(a, b, c, d, e int) {} // many-params
func Few(a, b, c, d int)     {}
func newT(name string) *T    { return &T{name: name} } // pattern/literal-constructor
func newChecked(name string) (*T, error) {
	if name == "" {
		return nil, errors.New("empty name")
	}
	return &T{name: name}, nil
}

func load() error {
	err := open("x", 0)
	if err != nil {
		log.Printf("load: %v", err) // error/log-and-return
		return fmt.Errorf("load: %w", err)
	}
	if err != nil {
		log.Printf("load: %v", err)
		return nil
	}
	_ = err                                     // error/blank-err
	return fmt.Errorf("failed to load %s", "x") // error/failed-to
}

func lint() {
	defer func() { recover() }() // error/recover
	x := 1                       //nolint:ineffassign
	// nolint in prose is not a directive.
	_ = x
}

// longHelper is used once but long enough to name a step.
func longHelper() int {
	a := 1
	b := 2
	return a + b
}

func useLong() int { return longHelper() }

// NewT is API: exported constructors are not reported.
func NewT(name string) *T { return &T{name: name} }

type helpers struct{}

func (helpers) Trim() string { return "" }

type opened struct{ *helpers }
