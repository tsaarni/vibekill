package golang_test

import (
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/golang"
)

func TestSyntaxErrorFailsParse(t *testing.T) {
	lang := golang.New()
	_, err := lang.Parse("broken.go", []byte("package p\nfunc F( {\n"), &vibekill.ParseContext{Data: map[string]any{}})
	if err == nil || !strings.Contains(err.Error(), "syntax error") {
		t.Fatalf("expected syntax error, got %v", err)
	}
}

func TestShadowedImportNotCountedAsUsedExport(t *testing.T) {
	src := `package p

import "example.com/net"

func f(net int) {
	_ = net.Dial()
}

func g() {
	_ = net.Listen()
}
`
	f, err := golang.New().Parse("p.go", []byte(src), &vibekill.ParseContext{Data: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.UsedExports) != 1 || f.UsedExports[0].Name != "Listen" {
		t.Fatalf("UsedExports = %+v, want only Listen", f.UsedExports)
	}
}

func TestShortVarDoesNotShadowOwnRHS(t *testing.T) {
	src := `package p

import "path"

func f() string {
	path := path.Join("a", "b")
	return path
}
`
	f, err := golang.New().Parse("p.go", []byte(src), &vibekill.ParseContext{Data: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.UsedExports) != 1 || f.UsedExports[0].ModulePath != "path" || f.UsedExports[0].Name != "Join" {
		t.Fatalf("UsedExports = %+v, want path.Join", f.UsedExports)
	}
}

func TestTrailingCommentNotDoc(t *testing.T) {
	src := `package p

var x = 1 // trailing comment
func Foo() {}
`
	f, err := golang.New().Parse("p.go", []byte(src), &vibekill.ParseContext{Data: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if f.Funcs[0].Doc != nil {
		t.Fatalf("Foo.Doc = %q, want nil for trailing comment on previous line", f.Funcs[0].Doc.Text)
	}
}
