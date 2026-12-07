package p

import "testing"

func TestSkip(t *testing.T) {
	t.Skip("flaky")
}
