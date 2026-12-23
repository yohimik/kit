package main

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/format"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/yohimik/kit/pkg/config"
)

const (
	activePackageMode   = 0
	packageFormat       = "package %s\n\nimport kitconfig \"github.com/yohimik/kit/pkg/config\"\n"
	tableFormat         = "\nfunc %s(" + destinationName + " *%s) kitconfig.Fields {\nreturn kitconfig.Fields{\n"
	tableDocFormat      = "\n// %s binds configuration keys to a %s destination."
	fieldFormat         = "%q: %s,\n"
	tableEnd            = "}\n}\n"
	tableSuffix         = "Fields"
	helperPrefix        = "configgen"
	importAlias         = "kitconfig"
	missingStructFormat = "configgen: %s must be a non-generic struct in the current package"
	nameConflictFormat  = "configgen: %s is already declared in the current package"
	keyConflictFormat   = "configgen: %s.%s and %s.%s both map to %q"
	fieldErrorFormat    = "configgen: %s.%s: %w"
	embeddedErrorFormat = "configgen: %s has an embedded field, use a named field or skip it with %s:\"-\""
	ignoredKey          = "-"
	tagSeparator        = ":"
	tagSpace            = " "
	optionSeparator     = ","
	invalidTagFormat    = "configgen: %s has an invalid %s tag"
	firstTable          = 0
	noNames             = 0
)

// Queue each reachable type once so recursive models can refer back to a table.
type generator struct {
	opts    options
	structs map[string]*ast.StructType
	names   map[string]token.Token
	tables  map[string]string
	queue   []string
}

func generate(dir string, opts options) ([]byte, error) {
	pkg, err := build.Default.ImportDir(dir, activePackageMode)
	if err != nil {
		return nil, err
	}
	g := generator{
		opts: opts, structs: make(map[string]*ast.StructType),
		names: make(map[string]token.Token), tables: make(map[string]string),
	}
	files := token.NewFileSet()
	for _, name := range slices.Concat(pkg.GoFiles, pkg.CgoFiles) {
		if name == opts.output {
			continue
		}
		file, err := parser.ParseFile(files, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		g.index(file)
	}
	if _, exists := g.names[importAlias]; exists {
		return nil, fmt.Errorf(nameConflictFormat, importAlias)
	}
	if g.structs[opts.root] == nil {
		return nil, fmt.Errorf(missingStructFormat, opts.root)
	}
	g.table(opts.root)
	var code strings.Builder
	fmt.Fprintf(&code, headerFormat, opts.root)
	fmt.Fprintf(&code, packageFormat, pkg.Name)
	for i := firstTable; i < len(g.queue); i++ {
		if err := g.writeTable(&code, g.queue[i]); err != nil {
			return nil, err
		}
	}
	return format.Source([]byte(code.String()))
}

func (g *generator) index(file *ast.File) {
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if decl.Recv == nil {
				g.names[decl.Name.Name] = token.FUNC
			}
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				switch spec := spec.(type) {
				case *ast.TypeSpec:
					g.names[spec.Name.Name] = token.TYPE
					if spec.TypeParams == nil {
						g.structs[spec.Name.Name], _ = ast.Unparen(spec.Type).(*ast.StructType)
					}
				case *ast.ValueSpec:
					for _, name := range spec.Names {
						g.names[name.Name] = decl.Tok
					}
				}
			}
		}
	}
}

func (g *generator) table(name string) string {
	if fn := g.tables[name]; fn != emptyName {
		return fn
	}
	fn := name + tableSuffix
	if name != g.opts.root {
		fn = helperPrefix + g.opts.root + fn
	}
	g.tables[name] = fn
	g.queue = append(g.queue, name)
	return fn
}

func (g *generator) writeTable(code *strings.Builder, name string) error {
	fn := g.tables[name]
	if _, exists := g.names[fn]; exists {
		return fmt.Errorf(nameConflictFormat, fn)
	}
	if ast.IsExported(fn) {
		fmt.Fprintf(code, tableDocFormat, fn, name)
	}
	fmt.Fprintf(code, tableFormat, fn, name)
	keys := make(map[string]string)
	for _, field := range g.structs[name].Fields.List {
		tag, err := readTag(field.Tag, g.opts.tag)
		if err != nil {
			return fmt.Errorf(invalidTagFormat, name, g.opts.tag)
		}
		keyName, options, _ := strings.Cut(tag, optionSeparator)
		if keyName == ignoredKey {
			continue
		}
		if len(field.Names) == noNames {
			return fmt.Errorf(embeddedErrorFormat, name, g.opts.tag)
		}
		for _, ident := range field.Names {
			if !ident.IsExported() {
				continue
			}
			key := config.Fold(firstName(keyName, ident.Name))
			if previous, ok := keys[key]; ok {
				return fmt.Errorf(keyConflictFormat, name, previous, name, ident.Name, key)
			}
			keys[key] = ident.Name
			setter, err := g.fieldSetter(field.Type, destinationPrefix+ident.Name, options)
			if err != nil {
				return fmt.Errorf(fieldErrorFormat, name, ident.Name, err)
			}
			fmt.Fprintf(code, fieldFormat, key, setter)
		}
	}
	code.WriteString(tableEnd)
	return nil
}

func firstName(tag, field string) string {
	if tag != emptyName {
		return tag
	}
	return field
}

func readTag(literal *ast.BasicLit, key string) (string, error) {
	if literal == nil {
		return emptyName, nil
	}
	tags, err := strconv.Unquote(literal.Value)
	if err != nil {
		return emptyName, err
	}
	for tags = strings.TrimSpace(tags); tags != emptyName; tags = strings.TrimSpace(tags) {
		name, rest, ok := strings.Cut(tags, tagSeparator)
		if !ok || strings.Contains(name, tagSpace) {
			return emptyName, strconv.ErrSyntax
		}
		quoted, err := strconv.QuotedPrefix(rest)
		if err != nil {
			return emptyName, err
		}
		if name == key {
			return strconv.Unquote(quoted)
		}
		tags = rest[len(quoted):]
	}
	return emptyName, nil
}
