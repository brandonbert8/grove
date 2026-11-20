package openapi

import (
	"fmt"
	"hash/fnv"
	"reflect"
	"strconv"
	"strings"
)

// JSONSchema is a subset of JSON Schema for DTO documentation.
type JSONSchema map[string]any

// SchemaFor builds a self-contained object schema from a struct type T
// using json + validate tags (the NestJS DTO → OpenAPI equivalent):
//
//	type CreateUser struct {
//	    Name  string `json:"name" validate:"required,min=2,max=80"`
//	    Email string `json:"email" validate:"required,email"`
//	    Age   int    `json:"age" validate:"gte=0,lte=150"`
//	}
//	schema := openapi.SchemaFor[CreateUser]()
//
// Nested structs are inlined; recursive types stop at the repeated type
// (the nested node renders as a plain object) so schemas never recurse
// forever. Prefer WithBody[T]/WithResponse[T] for reusable $refs.
func SchemaFor[T any]() JSONSchema {
	return inlineSchema(reflect.TypeOf((*T)(nil)).Elem(), map[reflect.Type]bool{})
}

// SchemaRefFor builds a schema whose named struct types are emitted as
// $refs, returning the component definitions they point at. WithBody and
// WithResponse use it to keep specs small and cycle-safe; it is exported
// for callers assembling grove.WithBodySchema/WithSchemas by hand.
func SchemaRefFor[T any]() (JSONSchema, map[string]any) {
	return schemaRefsFor(reflect.TypeOf((*T)(nil)).Elem())
}

func schemaRefsFor(t reflect.Type) (JSONSchema, map[string]any) {
	c := &schemaCollector{
		defs:  map[string]JSONSchema{},
		names: map[reflect.Type]string{},
		used:  map[string]reflect.Type{},
	}
	root := c.schemaOf(t)
	defs := make(map[string]any, len(c.defs))
	for name, def := range c.defs {
		defs[name] = map[string]any(def)
	}
	return root, defs
}

func inlineSchema(t reflect.Type, seen map[reflect.Type]bool) JSONSchema {
	if t == nil {
		return JSONSchema{"type": "object"}
	}
	t, isPtr := deref(t)
	s := inlineBaseSchema(t, seen)
	if isPtr {
		s = nullableSchema(s)
	}
	return s
}

func inlineBaseSchema(t reflect.Type, seen map[reflect.Type]bool) JSONSchema {
	switch t.Kind() {
	case reflect.Struct:
		if isTime(t) {
			return JSONSchema{"type": "string", "format": "date-time"}
		}
		if seen[t] {
			return JSONSchema{"type": "object"}
		}
		seen[t] = true
		defer delete(seen, t)
		return inlineObjectSchema(t, seen)
	case reflect.Slice, reflect.Array:
		return JSONSchema{"type": "array", "items": inlineSchema(t.Elem(), seen)}
	case reflect.Map:
		return JSONSchema{"type": "object", "additionalProperties": inlineSchema(t.Elem(), seen)}
	case reflect.String:
		return JSONSchema{"type": "string"}
	case reflect.Bool:
		return JSONSchema{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return JSONSchema{"type": kindNumeric(t.Kind())}
	case reflect.Interface:
		return JSONSchema{"type": "object"}
	default:
		return JSONSchema{"type": "string"}
	}
}

func inlineObjectSchema(t reflect.Type, seen map[reflect.Type]bool) JSONSchema {
	props := map[string]any{}
	var required []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, omit := jsonFieldName(f)
		if omit {
			continue
		}
		props[name] = inlineFieldSchema(f, seen)
		if isRequired(f.Tag.Get("validate")) {
			required = append(required, name)
		}
	}
	out := JSONSchema{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func inlineFieldSchema(f reflect.StructField, seen map[reflect.Type]bool) JSONSchema {
	t, isPtr := deref(f.Type)
	s := inlineBaseSchema(t, seen)
	if isNumeric(t.Kind()) && strings.Contains(f.Tag.Get("validate"), "email") {
		s = JSONSchema{"type": "string"}
	}
	applyFieldTags(s, f)
	if isPtr {
		s = nullableSchema(s)
	}
	return s
}

// schemaCollector emits named structs as $refs and records their
// definitions, so shared DTOs are emitted once and recursive types
// terminate on the reference instead of recursing.
type schemaCollector struct {
	defs  map[string]JSONSchema
	names map[reflect.Type]string
	used  map[string]reflect.Type
}

func (c *schemaCollector) schemaOf(t reflect.Type) JSONSchema {
	if t == nil {
		return JSONSchema{"type": "object"}
	}
	t, isPtr := deref(t)
	s := c.baseSchema(t)
	if isPtr {
		s = nullableSchema(s)
	}
	return s
}

func (c *schemaCollector) baseSchema(t reflect.Type) JSONSchema {
	switch t.Kind() {
	case reflect.Struct:
		if isTime(t) {
			return JSONSchema{"type": "string", "format": "date-time"}
		}
		if t.Name() != "" && t.PkgPath() != "" {
			return c.ref(t)
		}
		return c.objectSchema(t)
	case reflect.Slice, reflect.Array:
		return JSONSchema{"type": "array", "items": c.schemaOf(t.Elem())}
	case reflect.Map:
		return JSONSchema{"type": "object", "additionalProperties": c.schemaOf(t.Elem())}
	case reflect.String:
		return JSONSchema{"type": "string"}
	case reflect.Bool:
		return JSONSchema{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return JSONSchema{"type": kindNumeric(t.Kind())}
	case reflect.Interface:
		return JSONSchema{"type": "object"}
	default:
		return JSONSchema{"type": "string"}
	}
}

func (c *schemaCollector) objectSchema(t reflect.Type) JSONSchema {
	props := map[string]any{}
	var required []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, omit := jsonFieldName(f)
		if omit {
			continue
		}
		props[name] = c.fieldSchema(f)
		if isRequired(f.Tag.Get("validate")) {
			required = append(required, name)
		}
	}
	out := JSONSchema{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func (c *schemaCollector) fieldSchema(f reflect.StructField) JSONSchema {
	t, isPtr := deref(f.Type)
	s := c.baseSchema(t)
	if isNumeric(t.Kind()) && strings.Contains(f.Tag.Get("validate"), "email") {
		s = JSONSchema{"type": "string"}
	}
	applyFieldTags(s, f)
	if isPtr {
		s = nullableSchema(s)
	}
	return s
}

func (c *schemaCollector) ref(t reflect.Type) JSONSchema {
	name := c.nameFor(t)
	if _, ok := c.defs[name]; !ok {
		c.defs[name] = JSONSchema{"type": "object"}
		c.defs[name] = c.objectSchema(t)
	}
	return JSONSchema{"$ref": "#/components/schemas/" + name}
}

func (c *schemaCollector) nameFor(t reflect.Type) string {
	if name, ok := c.names[t]; ok {
		return name
	}
	base := componentName(t)
	name := base
	for i := 2; ; i++ {
		if prev, ok := c.used[name]; !ok || prev == t {
			break
		}
		name = fmt.Sprintf("%s_%d", base, i)
	}
	c.names[t] = name
	c.used[name] = t
	return name
}

// componentName builds a stable, collision-resistant key from the Go
// package and type name (the short hash disambiguates same-named types
// in different packages).
func componentName(t reflect.Type) string {
	name := sanitizeComponent(t.Name())
	pkg := t.PkgPath()
	if pkg == "" {
		return name
	}
	if i := strings.LastIndexByte(pkg, '/'); i >= 0 {
		pkg = pkg[i+1:]
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(t.PkgPath()))
	return sanitizeComponent(pkg) + "_" + name + "_" + fmt.Sprintf("%08x", h.Sum32())
}

func sanitizeComponent(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '_', r == '-', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "Schema"
	}
	return b.String()
}

func deref(t reflect.Type) (reflect.Type, bool) {
	isPtr := false
	for t != nil && t.Kind() == reflect.Pointer {
		isPtr = true
		t = t.Elem()
	}
	return t, isPtr
}

func nullableSchema(s JSONSchema) JSONSchema {
	if typ, ok := s["type"].(string); ok {
		s["type"] = []any{typ, "null"}
		return s
	}
	if _, ok := s["$ref"]; ok {
		return JSONSchema{"anyOf": []any{s, JSONSchema{"type": "null"}}}
	}
	return s
}

func applyFieldTags(s JSONSchema, f reflect.StructField) {
	validate := f.Tag.Get("validate")
	applyValidateConstraints(s, validate)
	if strings.Contains(validate, "email") {
		s["format"] = "email"
	}
	if strings.Contains(validate, "uuid") {
		s["format"] = "uuid"
	}
	if strings.Contains(validate, "url") {
		s["format"] = "uri"
	}
	if d := f.Tag.Get("description"); d != "" {
		s["description"] = d
	}
}

func isTime(t reflect.Type) bool {
	return t.PkgPath() == "time" && t.Name() == "Time"
}

func isNumeric(k reflect.Kind) bool {
	switch k {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	default:
		return false
	}
}

func jsonFieldName(f reflect.StructField) (string, bool) {
	tag, ok := f.Tag.Lookup("json")
	if !ok {
		return f.Name, false
	}
	parts := strings.Split(tag, ",")
	if parts[0] == "-" {
		return "", true
	}
	if parts[0] != "" {
		return parts[0], false
	}
	return f.Name, false
}

func kindNumeric(k reflect.Kind) string {
	switch k {
	case reflect.Float32, reflect.Float64:
		return "number"
	default:
		return "integer"
	}
}

func isRequired(validate string) bool {
	for _, r := range strings.Split(validate, ",") {
		if n, _, _ := strings.Cut(strings.TrimSpace(r), "="); n == "required" {
			return true
		}
	}
	return false
}

func applyValidateConstraints(s JSONSchema, validate string) {
	for _, r := range strings.Split(validate, ",") {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		name, param, _ := strings.Cut(r, "=")
		switch name {
		case "min":
			// Length for strings, value for numbers: emit both when ambiguous
			// is impossible without kind; minLength is the common DTO case.
			if n, ok := parseNum(param); ok {
				if s["type"] == "string" || s["type"] == "array" {
					s["minLength"] = n
				} else {
					s["minimum"] = n
				}
			}
		case "max":
			if n, ok := parseNum(param); ok {
				if s["type"] == "string" || s["type"] == "array" {
					s["maxLength"] = n
				} else {
					s["maximum"] = n
				}
			}
		case "len":
			if n, ok := parseNum(param); ok {
				s["minLength"] = n
				s["maxLength"] = n
			}
		case "gte":
			if n, ok := parseNum(param); ok {
				s["minimum"] = n
			}
		case "lte":
			if n, ok := parseNum(param); ok {
				s["maximum"] = n
			}
		case "oneof":
			s["enum"] = strings.Fields(param)
		}
	}
}

func parseNum(s string) (any, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, false
	}
	if i, err := strconv.Atoi(s); err == nil {
		return i, true
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f, true
	}
	return nil, false
}
