package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Stated intent: a test fails when an identifier AGENTS.md names no longer
// exists. It reads the backticked spans that are a file, a symbol or a file
// with a symbol; commands and expressions are not checked. It proves a name
// still exists, not that the sentence around it is true.

// notInRepo are names AGENTS.md uses for files a checkout does not hold.
var notInRepo = map[string]bool{
	"config.yml": true, // the user's own config
	"internal/db/migrations/NNNN_description.sql": true, // a name to fill in
}

type index struct {
	paths   []string
	pkgs    map[string]map[string]bool // package → top-level and method names
	members map[string]map[string]bool // type → fields and methods
	files   map[string]map[string]bool // Go file → names it declares
	idents  map[string]bool            // every Go identifier
	words   map[string]bool            // words in literals, SQL and YAML
}

var (
	wordRE   = regexp.MustCompile(`[A-Za-z_]\w*`)
	fileSym  = regexp.MustCompile(`^([\w./-]+\.go): (\w+)(\(.*\))?$`)
	callRE   = regexp.MustCompile(`^([\w.]+)(\(.*\)|\[.*\])$`)
	keyValue = regexp.MustCompile(`^(\w+): \w+$`)
	pathRE   = regexp.MustCompile(`^[\w.*/-]+$`)
	fileExt  = regexp.MustCompile(`\.(go|mod|yml|yaml|md|sql|json|tape)$`)
	symbolRE = regexp.MustCompile(`^[A-Za-z_]\w*(\.[A-Za-z_]\w*)*\*?$`)
	comments = regexp.MustCompile(`(?m)(--|#).*$`)
)

func add(m map[string]map[string]bool, key, name string) {
	if m[key] == nil {
		m[key] = map[string]bool{}
	}
	m[key][name] = true
}

func (ix *index) addGo(t *testing.T, p string) {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg := strings.TrimSuffix(f.Name.Name, "_test")
	declare := func(name string) {
		add(ix.pkgs, pkg, name)
		add(ix.files, p, name)
	}
	isTest := strings.HasSuffix(p, "_test.go")
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			ix.idents[n.Name] = true
		case *ast.BasicLit:
			if n.Kind != token.STRING {
				break
			}
			s, err := strconv.Unquote(n.Value)
			if err != nil {
				break
			}
			// Messages and lists quote Go names, which would keep a removed
			// one alive. So a mixed-case word counts only from a multi-line
			// document, where the GraphQL field names are, and a test adds
			// only a literal that is one word in a single case: a view name,
			// an environment variable.
			words := wordRE.FindAllString(s, -1)
			if isTest && (len(words) != 1 || words[0] != s) {
				break
			}
			document := !isTest && strings.Contains(s, "\n")
			for _, w := range words {
				if document || w == strings.ToLower(w) || w == strings.ToUpper(w) {
					ix.words[w] = true
				}
			}
		case *ast.FuncDecl:
			declare(n.Name.Name)
			if n.Recv != nil {
				recv := n.Recv.List[0].Type
				if star, ok := recv.(*ast.StarExpr); ok {
					recv = star.X
				}
				if id, ok := recv.(*ast.Ident); ok {
					add(ix.members, id.Name, n.Name.Name)
				}
			}
		case *ast.TypeSpec:
			declare(n.Name.Name)
			var fields *ast.FieldList
			switch tp := n.Type.(type) {
			case *ast.StructType:
				fields = tp.Fields
			case *ast.InterfaceType:
				fields = tp.Methods
			}
			if fields != nil {
				for _, field := range fields.List {
					for _, name := range field.Names {
						add(ix.members, n.Name.Name, name.Name)
					}
				}
			}
		case *ast.ValueSpec:
			for _, name := range n.Names {
				declare(name.Name)
			}
		}
		return true
	})
}

func buildIndex(t *testing.T) *index {
	t.Helper()
	ix := &index{
		pkgs: map[string]map[string]bool{}, members: map[string]map[string]bool{},
		files: map[string]map[string]bool{}, idents: map[string]bool{}, words: map[string]bool{},
	}
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		p = filepath.ToSlash(p)
		ix.paths = append(ix.paths, p)
		switch {
		case d.IsDir() || p == "guidance_test.go":
		case strings.HasSuffix(p, ".go"):
			ix.addGo(t, p)
		case strings.HasSuffix(p, ".sql"), strings.HasSuffix(p, ".yml"), strings.HasSuffix(p, ".tape"):
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for _, w := range wordRE.FindAllString(comments.ReplaceAllString(string(b), ""), -1) {
				ix.words[w] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

// matching returns the repo paths that end in pattern, which may hold * and
// the NNNN of a migration number.
func (ix *index) matching(pattern string) []string {
	pattern = strings.ReplaceAll(pattern, "NNNN", "[0-9][0-9][0-9][0-9]")
	n := strings.Count(pattern, "/") + 1
	var out []string
	for _, p := range ix.paths {
		parts := strings.Split(p, "/")
		if len(parts) < n {
			continue
		}
		if ok, _ := path.Match(pattern, strings.Join(parts[len(parts)-n:], "/")); ok {
			out = append(out, p)
		}
	}
	return out
}

func (ix *index) name(s string) bool {
	if prefix, ok := strings.CutSuffix(s, "*"); ok {
		for n := range ix.idents {
			if strings.HasPrefix(n, prefix) {
				return true
			}
		}
		return false
	}
	// _POST, written after STATLINE_DUMP_PRE, stands for the sibling name.
	if strings.HasPrefix(s, "_") {
		for w := range ix.words {
			if strings.HasSuffix(w, s) {
				return true
			}
		}
		return false
	}
	return ix.idents[s] || ix.words[s]
}

// symbol resolves a dotted name. Where the first part is one of this repo's
// packages or types, each further part must belong to the one before it.
func (ix *index) symbol(s string) bool {
	parts := strings.Split(s, ".")
	scope := ix.pkgs[parts[0]]
	if scope == nil {
		scope = ix.members[parts[0]]
	}
	if scope == nil || len(parts) == 1 {
		for _, p := range parts {
			if !ix.name(p) {
				return false
			}
		}
		return true
	}
	for _, p := range parts[1:] {
		if !scope[p] {
			return false
		}
		scope = ix.members[p]
	}
	return true
}

// check reports whether span names something that should exist, and whether
// it does.
func (ix *index) check(span string) (checked, found bool) {
	if notInRepo[span] {
		return false, false
	}
	s := strings.ReplaceAll(strings.ReplaceAll(span, "(*", ""), ").", ".")
	if m := fileSym.FindStringSubmatch(s); m != nil {
		for _, p := range ix.matching(m[1]) {
			if ix.files[p][m[2]] {
				return true, true
			}
		}
		return true, false
	}
	if m := callRE.FindStringSubmatch(s); m != nil {
		s = m[1]
	} else if m := keyValue.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	s = strings.TrimPrefix(s, ":")
	switch {
	case strings.HasPrefix(s, "-") || strings.HasPrefix(s, "./"):
		return false, false
	case pathRE.MatchString(s) && (strings.Contains(s, "/") || fileExt.MatchString(s)):
		return true, len(ix.matching(s)) > 0
	case symbolRE.MatchString(s):
		return true, ix.symbol(s)
	}
	return false, false
}

func TestGuidanceNamesExist(t *testing.T) {
	b, err := os.ReadFile("AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	text = regexp.MustCompile("(?ms)^```.*?^```").ReplaceAllString(text, "")
	ix := buildIndex(t)

	checked := 0
	for _, m := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(text, -1) {
		span := strings.Join(strings.Fields(m[1]), " ")
		ok, found := ix.check(span)
		if !ok {
			continue
		}
		checked++
		if !found {
			t.Errorf("AGENTS.md names `%s`, which is not in the repository", span)
		}
	}
	// A broken span pattern would otherwise pass by checking nothing.
	if checked < 200 {
		t.Errorf("checked %d names in AGENTS.md, expected the few hundred it holds", checked)
	}
}
