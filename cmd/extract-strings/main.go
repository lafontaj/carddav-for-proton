// Command extract-strings writes the translation template from the code.
//
// It reads every Go file of the module, except tests, and collects the
// constant texts given to i18n.T, i18n.N and the helpers named wrap,
// which pass their text on to i18n.T. Texts built by joining constant
// strings with + are joined. A text given as a variable cannot be
// collected: it is reported, and the command fails, unless it is the
// helper's own pass-through.
//
// The template carries no line numbers, so that adding a line of code
// does not rewrite it.
//
//	go run ./cmd/extract-strings > i18n/locale/carddav-for-proton.pot
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// entry is one message to translate.
type entry struct {
	id, plural string
}

// skipDirs are not part of the program.
var skipDirs = map[string]bool{".git": true, ".outils": true, "notes": true, "bin": true, "assets": true}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	pot, n, problems, err := extract(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(os.Stderr, p)
		}
		os.Exit(1)
	}
	fmt.Print(pot)
	fmt.Fprintf(os.Stderr, "%d messages\n", n)
}

// extract returns the template of the module under root, how many
// messages it holds, and the texts that could not be collected.
func extract(root string) (string, int, []string, error) {
	found := map[string]entry{}
	var problems []string
	fset := token.NewFileSet()

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), "_") || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			kind, first := callKind(call)
			if kind == "" {
				return true
			}
			pos := fset.Position(call.Pos())
			need := 1
			if kind == "N" {
				need = 2
			}
			if len(call.Args) < first+need {
				return true
			}
			var texts []string
			for i := 0; i < need; i++ {
				s, ok := constString(call.Args[first+i])
				if !ok {
					if !passThrough(call.Args[first+i]) {
						problems = append(problems, fmt.Sprintf("%s: text is not a constant", pos))
					}
					return true
				}
				texts = append(texts, s)
			}
			e := entry{id: texts[0]}
			if need == 2 {
				e.plural = texts[1]
			}
			if old, dup := found[e.id]; dup && old.plural != e.plural {
				problems = append(problems, fmt.Sprintf("%s: %q used with two plural forms", pos, e.id))
			}
			found[e.id] = e
			return true
		})
		return nil
	})
	if err != nil {
		return "", 0, nil, err
	}

	ids := make([]string, 0, len(found))
	for id := range found {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	var b strings.Builder
	b.WriteString(header)
	for _, id := range ids {
		e := found[id]
		b.WriteString("\n")
		writeString(&b, "msgid", e.id)
		if e.plural != "" {
			writeString(&b, "msgid_plural", e.plural)
			b.WriteString("msgstr[0] \"\"\nmsgstr[1] \"\"\n")
		} else {
			b.WriteString("msgstr \"\"\n")
		}
	}
	return b.String(), len(ids), problems, nil
}

const header = `# Translation template of carddav-for-proton.
# Written by cmd/extract-strings: do not edit by hand.
msgid ""
msgstr ""
"Project-Id-Version: carddav-for-proton\n"
"MIME-Version: 1.0\n"
"Content-Type: text/plain; charset=UTF-8\n"
"Content-Transfer-Encoding: 8bit\n"
`

// callKind tells whether call gives a text to translate, and at which
// argument the text starts.
func callKind(call *ast.CallExpr) (kind string, first int) {
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		if pkg, ok := fn.X.(*ast.Ident); ok && pkg.Name == "i18n" {
			switch fn.Sel.Name {
			case "T":
				return "T", 0
			case "N":
				return "N", 0
			}
		}
	case *ast.Ident:
		if fn.Name == "wrap" {
			return "T", 1
		}
	}
	return "", 0
}

// constString evaluates a constant text: a literal, or literals joined
// with +.
func constString(e ast.Expr) (string, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(v.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", false
		}
		l, ok1 := constString(v.X)
		r, ok2 := constString(v.Y)
		return l + r, ok1 && ok2
	case *ast.ParenExpr:
		return constString(v.X)
	}
	return "", false
}

// passThrough recognises the helper's own call, i18n.T(msgid, args...),
// whose text was collected where the helper is called.
func passThrough(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "msgid"
}

// writeString writes a keyword and its text in the PO format, one line per
// line of the text, as xgettext does.
func writeString(b *strings.Builder, keyword, s string) {
	lines := strings.SplitAfter(s, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) <= 1 {
		fmt.Fprintf(b, "%s %s\n", keyword, poQuote(s))
		return
	}
	fmt.Fprintf(b, "%s \"\"\n", keyword)
	for _, l := range lines {
		fmt.Fprintf(b, "%s\n", poQuote(l))
	}
}

// poQuote writes a text between quotes with the escapes of the PO format.
func poQuote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`)
	return `"` + r.Replace(s) + `"`
}
