package typescript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/tsaarni/vibekill"
)

type tsConfig struct {
	dir     string
	baseURL string
	paths   map[string][]string
}

type tsConfigCache map[string]*tsConfig

func getTSConfigs(ctx *vibekill.ParseContext) tsConfigCache {
	if ctx == nil {
		return tsConfigCache{}
	}
	if c, ok := ctx.Data["ts.configs"].(tsConfigCache); ok {
		return c
	}
	c := tsConfigCache{}
	ctx.Data["ts.configs"] = c
	return c
}

func (c tsConfigCache) forDir(dir string) *tsConfig {
	abs, _ := filepath.Abs(dir)
	if cfg, ok := c[abs]; ok {
		return cfg
	}
	if cfg := readTSConfig(filepath.Join(abs, "tsconfig.json")); cfg != nil {
		c[abs] = cfg
		return cfg
	}
	parent := filepath.Dir(abs)
	if parent == abs {
		c[abs] = nil
		return nil
	}
	cfg := c.forDir(parent)
	c[abs] = cfg
	return cfg
}

func readTSConfig(file string) *tsConfig {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var raw struct {
		CompilerOptions struct {
			BaseURL string              `json:"baseUrl"`
			Paths   map[string][]string `json:"paths"`
		} `json:"compilerOptions"`
	}
	if err := json.Unmarshal(stripJSONC(data), &raw); err != nil {
		return nil
	}
	return &tsConfig{
		dir:     filepath.Dir(file),
		baseURL: raw.CompilerOptions.BaseURL,
		paths:   raw.CompilerOptions.Paths,
	}
}

// stripJSONC removes // and /* */ comments and trailing commas before } or ]
// from tsconfig.json so encoding/json can decode it.
func stripJSONC(src []byte) []byte {
	var noComments []byte
	inStr := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		if inStr {
			noComments = append(noComments, c)
			if c == '\\' && i+1 < len(src) {
				i++
				noComments = append(noComments, src[i])
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			noComments = append(noComments, c)
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '/' {
			for i < len(src) && src[i] != '\n' {
				i++
			}
			if i < len(src) {
				noComments = append(noComments, '\n')
			}
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '*' {
			i += 2
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		noComments = append(noComments, c)
	}
	var out []byte
	inStr = false
	for i := 0; i < len(noComments); i++ {
		c := noComments[i]
		if inStr {
			out = append(out, c)
			if c == '\\' && i+1 < len(noComments) {
				i++
				out = append(out, noComments[i])
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			out = append(out, c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(noComments) && (noComments[j] == ' ' || noComments[j] == '\t' || noComments[j] == '\n' || noComments[j] == '\r') {
				j++
			}
			if j < len(noComments) && (noComments[j] == '}' || noComments[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

// normalizeModulePath turns a TS file path into a canonical module identifier
// without extension, collapsing trailing /index so ./foo and ./foo/index.ts match.
func normalizeModulePath(filePath string) string {
	abs, err := filepath.Abs(filePath)
	if err != nil {
		abs = filePath
	}
	if real, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		abs = filepath.Join(real, filepath.Base(abs))
	}
	p := filepath.ToSlash(abs)
	for _, ext := range []string{".tsx", ".ts", ".jsx", ".js", ".mts", ".cts", ".mjs", ".cjs"} {
		if strings.HasSuffix(p, ext) {
			p = strings.TrimSuffix(p, ext)
			break
		}
	}
	p = strings.TrimSuffix(p, "/index")
	return p
}

// resolveImport resolves a TS import specifier relative to fromFile (including
// tsconfig.json paths and baseUrl) or returns the bare package specifier as-is.
func resolveImport(fromFile, spec string, ctx *vibekill.ParseContext) string {
	if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") || spec == "." || spec == ".." {
		target := filepath.Join(filepath.Dir(fromFile), spec)
		return normalizeModulePath(target)
	}
	cfg := getTSConfigs(ctx).forDir(filepath.Dir(fromFile))
	if cfg != nil {
		base := cfg.dir
		if cfg.baseURL != "" {
			base = filepath.Join(cfg.dir, cfg.baseURL)
		}
		for pattern, targets := range cfg.paths {
			if len(targets) == 0 {
				continue
			}
			if prefix, suffix, ok := strings.Cut(pattern, "*"); ok {
				if len(spec) >= len(prefix)+len(suffix) && strings.HasPrefix(spec, prefix) && strings.HasSuffix(spec, suffix) {
					mid := spec[len(prefix) : len(spec)-len(suffix)]
					repl := strings.Replace(targets[0], "*", mid, 1)
					return normalizeModulePath(filepath.Join(base, repl))
				}
			} else if spec == pattern {
				return normalizeModulePath(filepath.Join(base, targets[0]))
			}
		}
		if cfg.baseURL != "" {
			cand := filepath.Join(base, spec)
			if fileExistsTS(cand) {
				return normalizeModulePath(cand)
			}
		}
	}
	return spec
}

func fileExistsTS(base string) bool {
	for _, suffix := range []string{"", ".ts", ".tsx", "/index.ts", "/index.tsx"} {
		if info, err := os.Stat(base + suffix); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}
