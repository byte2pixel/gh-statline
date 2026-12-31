package metrics

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The guards read this package's source, because what they catch is code
// that no test runs yet: a query nobody added to the suites, or a
// positional parameter in a statement. They prove that a suite calls a
// query, not what it asserts about it.

type pkgFunc struct {
	file         string
	calls        []string
	runsSQL      bool
	readsReviews bool
}

var reviewsTable = regexp.MustCompile(`(?i)\b(from|join)\s+reviews\b`)

// packageSource parses every file of the package, tests included.
func packageSource(t *testing.T) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	files := map[string]*ast.File{}
	for _, p := range paths {
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files[p] = f
	}
	return fset, files
}

// packageFuncs skips methods: every query is a plain function, and matching
// a method by name alone would tie unrelated calls to it.
func packageFuncs(t *testing.T) map[string]pkgFunc {
	t.Helper()
	_, files := packageSource(t)
	funcs := map[string]pkgFunc{}
	for path, f := range files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil || fd.Recv != nil {
				continue
			}
			fn := pkgFunc{file: path}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CallExpr:
					switch c := n.Fun.(type) {
					case *ast.Ident:
						fn.calls = append(fn.calls, c.Name)
					case *ast.SelectorExpr:
						switch c.Sel.Name {
						case "Query", "QueryRow", "QueryContext", "QueryRowContext":
							fn.runsSQL = true
						}
					}
				case *ast.BasicLit:
					if n.Kind == token.STRING && reviewsTable.MatchString(n.Value) {
						fn.readsReviews = true
					}
				}
				return true
			})
			funcs[fd.Name.Name] = fn
		}
	}
	return funcs
}

// queries lists the exported functions that run SQL themselves or through
// unexported helpers, and those of them that read reviews. A loader that only
// composes other exported queries, like LoadDashboard, is not one.
func queries(funcs map[string]pkgFunc) (all, reviewReaders []string) {
	for name, fn := range funcs {
		if !ast.IsExported(name) || strings.HasSuffix(fn.file, "_test.go") {
			continue
		}
		var sql, reviews bool
		seen := map[string]bool{}
		var walk func(string)
		walk = func(n string) {
			f, ok := funcs[n]
			if !ok || seen[n] || (n != name && ast.IsExported(n)) {
				return
			}
			seen[n] = true
			sql = sql || f.runsSQL
			reviews = reviews || f.readsReviews
			for _, c := range f.calls {
				walk(c)
			}
		}
		walk(name)
		if sql {
			all = append(all, name)
			if reviews {
				reviewReaders = append(reviewReaders, name)
			}
		}
	}
	slices.Sort(all)
	slices.Sort(reviewReaders)
	return all, reviewReaders
}

// calledBy is what the functions of the suite files call and, when deep,
// everything those calls reach.
func calledBy(funcs map[string]pkgFunc, deep bool, suites ...string) map[string]bool {
	called := map[string]bool{}
	var visit func(string)
	visit = func(n string) {
		if called[n] {
			return
		}
		called[n] = true
		if deep {
			for _, c := range funcs[n].calls {
				visit(c)
			}
		}
	}
	for _, fn := range funcs {
		if slices.Contains(suites, fn.file) {
			for _, c := range fn.calls {
				visit(c)
			}
		}
	}
	return called
}

// Stated intent: a test fails when a metrics query is missing from the guard
// suites (AGENTS.md "A new team metric").
func TestEveryQueryIsInTheGuardSuites(t *testing.T) {
	funcs := packageFuncs(t)
	all, reviewReaders := queries(funcs)

	cases := []struct {
		suite   string
		queries []string
		called  map[string]bool
		fix     string
	}{
		{
			"the exclusion suite", all,
			calledBy(funcs, true, "exclusion_test.go"),
			"add it to takeSnapshot, with noise from excluded actors",
		},
		// Called by name: reaching a query through LoadDashboard would not
		// show that anything checks its filtered result.
		{
			"the repo-filter suite", all,
			calledBy(funcs, false, "repofilter_test.go", "coverage_test.go"),
			"call it with a repo filter in repofilter_test.go",
		},
		{
			"the thread-reply suite", reviewReaders,
			calledBy(funcs, true, "threadreply_test.go"),
			"it reads reviews, so give it a case in threadreply_test.go",
		},
	}
	for _, c := range cases {
		if len(c.queries) == 0 {
			t.Fatalf("%s: found no queries to check", c.suite)
		}
		for _, q := range c.queries {
			if !c.called[q] {
				t.Errorf("%s (%s) is missing from %s: %s", q, funcs[q].file, c.suite, c.fix)
			}
		}
	}
}

// Stated intent: a test fails when a positional ? appears in this package.
// Statements bind namedArgs, where argument order cannot be wrong.
func TestNoPositionalParameters(t *testing.T) {
	fset, files := packageSource(t)
	for path, f := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if ok && (lit.Kind == token.STRING || lit.Kind == token.CHAR) && strings.Contains(lit.Value, "?") {
				t.Errorf("%s: a literal holds a ?; bind a named parameter (namedArgs in query.go)", fset.Position(lit.Pos()))
			}
			return true
		})
	}
}
