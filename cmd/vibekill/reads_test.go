package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/tsaarni/vibekill"
)

// TestDocumentedChecks checks that docs/checks.md has the level and the
// languages of every check, and that default.yaml notes the languages of those
// that do not read all code.
func TestDocumentedChecks(t *testing.T) {
	cfg, err := load(nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../docs/checks.md")
	if err != nil {
		t.Fatal(err)
	}
	documented := map[string][]string{}
	for _, row := range regexp.MustCompile("(?m)^\\| `([a-z]+/[a-z-]+)` \\| ([^|]+) \\| ([^|]+) \\|").FindAllStringSubmatch(string(data), -1) {
		documented[row[1]] = row[2:]
	}
	var file struct{ Checks yaml.Node }
	if err := yaml.Unmarshal(defaultConfig, &file); err != nil {
		t.Fatal(err)
	}
	notes := map[string]string{}
	for i := 0; i < len(file.Checks.Content); i += 2 {
		key, value := file.Checks.Content[i], file.Checks.Content[i+1]
		if note, ok := strings.CutPrefix(key.LineComment+value.LineComment, "# only "); ok {
			notes[key.Value] = note
		}
	}
	for _, c := range allChecks(cfg) {
		if want := []string{cfg.Checks.levels[c.Name], reads(c)}; !slices.Equal(documented[c.Name], want) {
			t.Errorf("docs/checks.md has %q for %s, want %q", documented[c.Name], c.Name, want)
		}
		want := reads(c)
		if want == "all code" {
			want = ""
		}
		if notes[c.Name] != want {
			t.Errorf("default.yaml notes %q for %s, want %q", notes[c.Name], c.Name, want)
		}
		delete(documented, c.Name)
	}
	if len(documented) > 0 {
		t.Errorf("docs/checks.md has checks that do not exist: %v", documented)
	}
}

// TestProvides checks that each language records what it provides and nothing
// else that a check needs, on code that has every pattern the language can
// express.
func TestProvides(t *testing.T) {
	for name, src := range map[string]string{
		"a.go": `package a

type Door interface{ Open() }

type oak struct{ key string }

func (o oak) Open() {
	defer func() { recover() }()
	_ = err
}

func (o oak) GetKey() string { return o.key }

func newOak() oak { return oak{key: "a"} }
`,
		"a.ts": `interface Door { open(): void }
class Oak implements Door {
  key = "a";
  open() { try { this.x() } catch (err) {} }
  GetKey() { return this.key }
}
function newOak() { return { key: "a" } }
`,
		"A.java": `package a;
interface Door { void open(); }
class Oak implements Door {
  private String key;
  public void open() { try { x(); } catch (Exception err) {} }
  public String GetKey() { return key; }
  static Oak newOak() { return new Oak(); }
}
`,
		"a.py": `class Door(Protocol):
    def open(self): ...
class Oak(Door):
    def __init__(self): self.key = "a"
    def open(self):
        try:
            x()
        except Exception:
            pass
    def GetKey(self): return self.key
def newOak(): return {"key": "a"}
`,
		"a.md": "[key](gone.md)\n",
	} {
		file := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		langs := slices.DeleteFunc(allLangs(), func(l vibekill.Language) bool { return !l.MatchFile(file) })
		var want, got []string
		var checks []vibekill.Check
		for _, c := range allChecks(&config{}) {
			// Every language has comments at the top of a file. Whether they are
			// about the package is a convention that no record shows.
			if c.Needs == vibekill.Code || c.Needs == vibekill.PackageDocs {
				continue
			}
			if vibekill.Provides(langs[0], c.Needs) {
				want = append(want, c.Name)
			}
			// The check now runs on any language, and so shows what it records.
			c.Needs = langs[0].Caps().Provides[0]
			checks = append(checks, c)
		}
		r, err := vibekill.Run([]string{file}, langs, checks, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range r.Findings {
			got = append(got, f.Check)
		}
		slices.Sort(got)
		slices.Sort(want)
		if got = slices.Compact(got); !slices.Equal(got, want) {
			t.Errorf("%s: found by %v, want %v", name, got, want)
		}
	}
}
