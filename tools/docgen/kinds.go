package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/wasilak/nim/pkg/resource"
)

// typeDocs holds doc comments of one Go package: type → doc, and
// type → field → doc.
type typeDocs struct {
	types  map[string]string
	fields map[string]map[string]string
}

// parseDocs reads the doc comments of every struct in dir (tests skipped).
func parseDocs(dir string) (*typeDocs, error) {
	td := &typeDocs{types: map[string]string{}, fields: map[string]map[string]string{}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", dir, err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", name, err)
		}
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts := spec.(*ast.TypeSpec)
				doc := ts.Doc
				if doc == nil && len(gd.Specs) == 1 {
					doc = gd.Doc
				}
				td.types[ts.Name.Name] = clean(doc.Text())
				st, ok := ts.Type.(*ast.StructType)
				if !ok {
					continue
				}
				fields := map[string]string{}
				for _, fld := range st.Fields.List {
					text := fld.Doc.Text()
					if text == "" {
						text = fld.Comment.Text()
					}
					for _, n := range fld.Names {
						fields[n.Name] = clean(text)
					}
				}
				td.fields[ts.Name.Name] = fields
			}
		}
	}
	return td, nil
}

// clean joins a doc comment into one paragraph per blank line.
func clean(s string) string {
	paras := strings.Split(strings.TrimSpace(s), "\n\n")
	for i, p := range paras {
		paras[i] = strings.Join(strings.Fields(p), " ")
	}
	return strings.Join(paras, "\n\n")
}

// field is one documented manifest field, flattened to a dotted path.
type field struct {
	Path     string // spec.repos[].url
	Type     string // human type: string, list of object, ...
	Required bool
	Enum     []string
	Doc      string
	Owner    string // Go owner: GitRepo.URL (for lint messages)
}

// kind is one manifest kind.
type kind struct {
	Name   string
	Doc    string
	Type   reflect.Type // the resource struct
	Fields []field      // spec.* only; metadata is documented once
}

func buildKinds(docs *typeDocs) ([]kind, error) {
	var out []kind
	for _, name := range resource.Kinds() {
		r, err := resource.New(name)
		if err != nil {
			return nil, err
		}
		t := reflect.TypeOf(r).Elem()
		spec, ok := t.FieldByName("Spec")
		if !ok {
			return nil, fmt.Errorf("kind %s: no Spec field", name)
		}
		k := kind{Name: name, Doc: docs.types[t.Name()], Type: t}
		k.Fields = append(k.Fields, field{
			Path: "spec", Type: typeName(spec.Type), Required: isRequired(spec),
			Doc: specDoc(docs, spec.Type), Owner: t.Name() + ".Spec",
		})
		walk(docs, spec.Type, "spec.", &k.Fields, map[reflect.Type]bool{})
		out = append(out, k)
	}
	return out, nil
}

// metadataFields documents the common metadata block.
func metadataFields(docs *typeDocs) []field {
	var fs []field
	walk(docs, reflect.TypeOf(resource.BaseResource{}), "", &fs, map[reflect.Type]bool{})
	return fs
}

// specDoc uses the spec type's own doc comment.
func specDoc(docs *typeDocs, t reflect.Type) string {
	t = deref(t)
	return describe(docs.types[t.Name()], t.Name())
}

// describe drops the Go name that starts a Go doc comment, so
// "Root is the base directory" reads "The base directory".
func describe(doc, goName string) string {
	rest, ok := strings.CutPrefix(doc, goName+" ")
	if !ok {
		return doc
	}
	for _, verb := range []string{"is ", "are "} {
		if r, ok := strings.CutPrefix(rest, verb); ok {
			rest = r
			break
		}
	}
	if rest == "" {
		return doc
	}
	return strings.ToUpper(rest[:1]) + rest[1:]
}

// walk appends every yaml field of struct t under prefix.
func walk(docs *typeDocs, t reflect.Type, prefix string, out *[]field, seen map[reflect.Type]bool) {
	t = deref(t)
	if t.Kind() != reflect.Struct || seen[t] {
		return
	}
	seen[t] = true
	defer delete(seen, t)
	for i := range t.NumField() {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		name, inline, skip := yamlName(sf)
		if skip {
			continue
		}
		if inline {
			walk(docs, sf.Type, prefix, out, seen)
			continue
		}
		path := prefix + name
		*out = append(*out, field{
			Path:     path,
			Type:     typeName(sf.Type),
			Required: isRequired(sf),
			Enum:     enumOf(sf),
			Doc:      describe(docs.fields[t.Name()][sf.Name], sf.Name),
			Owner:    t.Name() + "." + sf.Name,
		})
		switch inner := deref(sf.Type); inner.Kind() {
		case reflect.Slice, reflect.Array:
			walk(docs, inner.Elem(), path+"[].", out, seen)
		case reflect.Map:
			walk(docs, inner.Elem(), path+".<key>.", out, seen)
		case reflect.Struct:
			walk(docs, inner, path+".", out, seen)
		}
	}
}

func deref(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// yamlName returns the yaml key of a field, whether it is inlined, and
// whether yaml ignores it.
func yamlName(sf reflect.StructField) (name string, inline, skip bool) {
	tag := sf.Tag.Get("yaml")
	if tag == "-" {
		return "", false, true
	}
	parts := strings.Split(tag, ",")
	for _, p := range parts[1:] {
		if p == "inline" {
			return "", true, false
		}
	}
	if parts[0] != "" {
		return parts[0], false, false
	}
	return strings.ToLower(sf.Name), false, false
}

func isRequired(sf reflect.StructField) bool {
	for p := range strings.SplitSeq(sf.Tag.Get("validate"), ",") {
		if p == "required" {
			return true
		}
	}
	return false
}

func enumOf(sf reflect.StructField) []string {
	for p := range strings.SplitSeq(sf.Tag.Get("validate"), ",") {
		if v, ok := strings.CutPrefix(p, "oneof="); ok {
			return strings.Fields(v)
		}
	}
	return nil
}

// typeName is the type as a reader sees it.
func typeName(t reflect.Type) string {
	t = deref(t)
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "bool"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "integer"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Slice, reflect.Array:
		return "list of " + typeName(t.Elem())
	case reflect.Map:
		return "map of " + typeName(t.Elem())
	case reflect.Struct:
		return "object"
	default:
		return "any"
	}
}

func lintKinds(kinds []kind, meta []field) []string {
	seen := map[string]bool{}
	var out []string
	add := func(owner, where string) {
		if !seen[owner] {
			seen[owner] = true
			out = append(out, fmt.Sprintf("%s (%s)", owner, where))
		}
	}
	for _, f := range meta {
		if f.Doc == "" {
			add(f.Owner, "metadata "+f.Path)
		}
	}
	for _, k := range kinds {
		if k.Doc == "" {
			add(k.Type.Name(), "kind "+k.Name)
		}
		for _, f := range k.Fields {
			if f.Doc == "" {
				add(f.Owner, k.Name+" "+f.Path)
			}
		}
	}
	return out
}
