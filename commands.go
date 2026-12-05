package volt

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
)

// MakeCommand is make:volt, which writes a functional component: its Go
// definition, its view (or an inline template), an optional test, and its
// entry in the components package's All list.
type MakeCommand struct {
	config *Config
	inline bool
	test   bool
	force  bool
}

// Name returns make:volt.
func (*MakeCommand) Name() string { return "make:volt" }

// Description describes the command.
func (*MakeCommand) Description() string { return "Create a new Volt component" }

// Flags declares --inline, --test, and --force.
func (m *MakeCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&m.inline, "inline", false, "Put the template in the Go definition")
	flags.BoolVar(&m.test, "test", false, "Create a test for the component")
	flags.BoolVar(&m.force, "force", false, "Overwrite the component if it exists")
}

// Arguments declares the component's name.
func (*MakeCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "NAME", Description: "The component's name, such as counter or posts.create", Required: true}}
}

// Run writes the component.
func (m *MakeCommand) Run(ctx context.Context, c *console.Console) error {
	cfg := Config{ComponentsDir: "components", ViewPrefix: "livewire"}
	if m.config != nil {
		cfg = *m.config
	}
	written, err := makeComponent(config.From(ctx).App.BasePath, cfg, c.Args[0], m.inline, m.test, m.force)
	if err != nil {
		return err
	}
	for _, path := range written {
		c.Success("Created `" + path + "`.")
	}

	return nil
}

var namePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*([._/-][A-Za-z0-9]+)*$`)

// names returns a component's registered name, Go identifier, file name,
// and view path: posts.create-form is posts.create-form, PostsCreateForm,
// posts_create_form.go, and posts/create-form.
func names(input string) (name, ident, file, viewPath string, err error) {
	input = strings.ReplaceAll(strings.TrimSpace(input), "/", ".")
	if !namePattern.MatchString(input) {
		return "", "", "", "", fmt.Errorf("the component name `%s` must start with a letter and have only letters, digits, dots, dashes, and underscores", input)
	}
	var segments, words []string
	for _, segment := range strings.Split(input, ".") {
		segment = kebab(segment)
		segments = append(segments, segment)
		words = append(words, strings.Split(segment, "-")...)
	}
	for _, w := range words {
		ident += strings.ToUpper(w[:1]) + w[1:]
	}
	file = strings.Join(words, "_")
	if strings.HasSuffix(file, "_test") {
		return "", "", "", "", fmt.Errorf("the component name `%s` can't end in `test`", input)
	}

	return strings.Join(segments, "."), ident, file + ".go", strings.Join(segments, "/"), nil
}

func kebab(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r == '_' || r == '-':
			b.WriteByte('-')
		case r >= 'A' && r <= 'Z':
			if i > 0 && !strings.HasSuffix(b.String(), "-") {
				b.WriteByte('-')
			}
			b.WriteRune(r + ('a' - 'A'))
		default:
			b.WriteRune(r)
		}
	}

	return b.String()
}

func makeComponent(base string, cfg Config, input string, inline, test, force bool) ([]string, error) {
	name, ident, file, viewPath, err := names(input)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(base, cfg.ComponentsDir)
	pkg := filepath.Base(cfg.ComponentsDir)
	rel := func(path string) string {
		r, _ := filepath.Rel(base, path)

		return filepath.ToSlash(r)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	goPath := filepath.Join(dir, file)
	source, err := definitionSource(pkg, ident, name, inline)
	if err != nil {
		return nil, err
	}
	if err := write(goPath, source, force); err != nil {
		return nil, fmt.Errorf("a component already exists at `%s`", rel(goPath))
	}
	written := []string{rel(goPath)}

	if !inline {
		viewFile := filepath.Join(base, "resources", "views", filepath.FromSlash(strings.ReplaceAll(cfg.ViewPrefix, ".", "/")), filepath.FromSlash(viewPath)+".html")
		if err := os.MkdirAll(filepath.Dir(viewFile), 0o755); err != nil {
			return nil, err
		}
		if err := write(viewFile, []byte(viewStub), force); err != nil {
			return nil, fmt.Errorf("a view already exists at `%s`", rel(viewFile))
		}
		written = append(written, rel(viewFile))
	}
	if test {
		testPath := filepath.Join(dir, strings.TrimSuffix(file, ".go")+"_test.go")
		if err := write(testPath, testSource(pkg, ident, name), force); err != nil {
			return nil, fmt.Errorf("a test already exists at `%s`", rel(testPath))
		}
		written = append(written, rel(testPath))
	}

	if err := addToAll(filepath.Join(dir, "components.go"), pkg, ident+","); err != nil {
		return nil, err
	}

	return written, nil
}

func write(path string, data []byte, force bool) error {
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if force {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)

	return errors.Join(err, f.Close())
}

// addToAll adds entry to the All list in path, creating the file if needed.
func addToAll(path, pkg, entry string) error {
	src, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		formatted, err := format.Source(fmt.Appendf(nil, componentsFile, pkg, entry))
		if err != nil {
			return err
		}

		return os.WriteFile(path, formatted, 0o644)
	}
	if err != nil {
		return err
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return fmt.Errorf("can't add the component to `%s`: %w", filepath.Base(path), err)
	}
	var list *ast.CompositeLit
	ast.Inspect(file, func(n ast.Node) bool {
		if spec, ok := n.(*ast.ValueSpec); ok && list == nil {
			for i, id := range spec.Names {
				if id.Name == "All" && i < len(spec.Values) {
					list, _ = spec.Values[i].(*ast.CompositeLit)
				}
			}
		}

		return true
	})
	if list == nil {
		return fmt.Errorf("can't find the All list in `%s`; add %s to it yourself", filepath.Base(path), entry)
	}
	for _, elt := range list.Elts {
		if id, ok := elt.(*ast.Ident); ok && id.Name+"," == entry {
			return nil
		}
	}
	at := fset.Position(list.Rbrace).Offset
	formatted, err := format.Source([]byte(string(src[:at]) + "\t" + entry + "\n" + string(src[at:])))
	if err != nil {
		return err
	}

	return os.WriteFile(path, formatted, 0o644)
}

const componentsFile = `// Package %[1]s holds the application's Livewire components.
package %[1]s

import livewire "github.com/reusserdesign/laravel-go-livewire"

// All lists the components, for livewire.Components in bootstrap/app.go.
var All = []livewire.Definition{
	%[2]s
}
`

const viewStub = `<div>
    {{/* */}}
</div>
`

func definitionSource(pkg, ident, name string, inline bool) ([]byte, error) {
	template := ""
	if inline {
		template = "\n\tv.Template(`<div>\n    {{/* */}}\n</div>`)"
	}
	source := fmt.Sprintf(`package %s

import volt "github.com/reusserdesign/laravel-go-volt"

// %[2]sState is the state of the %[3]s component.
type %[2]sState struct{}

// %[2]s is the %[3]s component.
var %[2]s = volt.Component(%[3]q, %[2]sState{}, func(v *volt.Builder[%[2]sState]) {%[4]s
})
`, pkg, ident, name, template)

	return format.Source([]byte(source))
}

func testSource(pkg, ident, name string) []byte {
	source := fmt.Sprintf(`package %s_test

import (
	"testing"

	"github.com/reusserdesign/laravel-go-volt/volttest"

	"app/tests"
)

func Test%sRenders(t *testing.T) {
	volttest.Test(t, tests.New(t), %q).AssertOK()
}
`, pkg, ident, name)
	formatted, err := format.Source([]byte(source))
	if err != nil {
		return []byte(source)
	}

	return formatted
}
